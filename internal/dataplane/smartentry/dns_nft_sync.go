// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	defaultDynamicIPTimeout = 2 * time.Hour
	minRefreshLeadRatio     = 2 // re-inject when < 50% of timeout remains
)

// IPSetInjector adds resolved IPv4 addresses into `table inet brain` set `vpn_dst` synchronously
// BEFORE the DNS reply is sent back to the client (zero race condition).
type IPSetInjector interface {
	InjectIPs(ctx context.Context, ips []string, ttl time.Duration) error
	LiveCount() int
}

// NFTInjector writes elements into `inet brain vpn_dst` with an in-memory dedup tracker
// that avoids ~95-99% of redundant `nft` invocations for already-populated IPs.
type NFTInjector struct {
	mu            sync.Mutex
	injectedUntil map[string]time.Time
	execFn        func(ctx context.Context, script string) error
	listFn        func(ctx context.Context) ([]byte, error)
}

// NewNFTInjector constructs a host nftables dynamic set injector.
func NewNFTInjector() *NFTInjector {
	return &NFTInjector{
		injectedUntil: make(map[string]time.Time, 256),
		execFn:        execNFTScript,
		listFn:        listKernelVPNDst,
	}
}

// InjectIPs synchronously adds any uncached or soon-to-expire IPv4 addresses into `inet brain vpn_dst`.
func (n *NFTInjector) InjectIPs(ctx context.Context, ips []string, ttl time.Duration) error {
	if len(ips) == 0 {
		return nil
	}
	effTTL := max(ttl, defaultDynamicIPTimeout)
	now := time.Now()
	refreshThreshold := effTTL / minRefreshLeadRatio

	toAdd := make([]string, 0, len(ips))
	n.mu.Lock()
	for _, raw := range ips {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is4() {
			continue
		}
		ip := addr.String()
		if exp, ok := n.injectedUntil[ip]; ok && exp.Sub(now) > refreshThreshold {
			continue
		}
		toAdd = append(toAdd, ip)
	}
	n.mu.Unlock()

	if len(toAdd) == 0 {
		return nil
	}

	timeoutSec := int(effTTL.Seconds())
	elems := make([]string, len(toAdd))
	for i, ip := range toAdd {
		elems[i] = fmt.Sprintf("%s timeout %ds", ip, timeoutSec)
	}
	script := fmt.Sprintf("add element inet brain vpn_dst { %s }\n", strings.Join(elems, ", "))
	if err := n.execFn(ctx, script); err != nil {
		return err
	}

	exp := now.Add(effTTL)
	n.mu.Lock()
	for _, ip := range toAdd {
		n.injectedUntil[ip] = exp
	}
	// Periodically prune expired entries to keep memory bounded.
	if len(n.injectedUntil) > 16384 {
		for k, v := range n.injectedUntil {
			if now.After(v) {
				delete(n.injectedUntil, k)
			}
		}
	}
	n.mu.Unlock()
	return nil
}

// LiveCount returns the number of currently tracked active IPs in `@vpn_dst`.
func (n *NFTInjector) LiveCount() int {
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	cnt := 0
	for k, v := range n.injectedUntil {
		if now.After(v) {
			delete(n.injectedUntil, k)
			continue
		}
		cnt++
	}
	return cnt
}

// SyncFromKernel seeds the in-memory tracker from live kernel `inet brain vpn_dst`
// elements so agent restarts preserve accurate `@vpn_dst` cardinality and dedup state (N-9).
func (n *NFTInjector) SyncFromKernel(ctx context.Context) int {
	if n.listFn == nil {
		return n.LiveCount()
	}
	raw, err := n.listFn(ctx)
	if err != nil || len(raw) == 0 {
		return n.LiveCount()
	}
	entries := parseNFTSetIPv4Expiries(raw)
	now := time.Now()

	n.mu.Lock()
	defer n.mu.Unlock()
	for ip, ttl := range entries {
		exp := now.Add(ttl)
		if cur, ok := n.injectedUntil[ip]; !ok || exp.After(cur) {
			n.injectedUntil[ip] = exp
		}
	}
	cnt := 0
	for k, v := range n.injectedUntil {
		if now.After(v) {
			delete(n.injectedUntil, k)
			continue
		}
		cnt++
	}
	return cnt
}

func parseNFTSetIPv4Expiries(raw []byte) map[string]time.Duration {
	var doc struct {
		NFTables []struct {
			Set *struct {
				Elem []json.RawMessage `json:"elem"`
			} `json:"set"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	out := make(map[string]time.Duration)
	record := func(ipStr string, ttl time.Duration) {
		addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
		if err != nil || !addr.Is4() {
			return
		}
		if ttl <= 0 {
			ttl = defaultDynamicIPTimeout
		}
		ip := addr.String()
		if cur, ok := out[ip]; !ok || ttl > cur {
			out[ip] = ttl
		}
	}
	for _, entry := range doc.NFTables {
		if entry.Set == nil {
			continue
		}
		for _, elem := range entry.Set.Elem {
			var plain string
			if json.Unmarshal(elem, &plain) == nil {
				record(plain, defaultDynamicIPTimeout)
				continue
			}
			var wrapped struct {
				Elem struct {
					Val     string  `json:"val"`
					Expires float64 `json:"expires"`
					Timeout float64 `json:"timeout"`
				} `json:"elem"`
			}
			if json.Unmarshal(elem, &wrapped) == nil && wrapped.Elem.Val != "" {
				sec := wrapped.Elem.Expires
				if sec <= 0 {
					sec = wrapped.Elem.Timeout
				}
				record(wrapped.Elem.Val, time.Duration(sec*float64(time.Second)))
			}
		}
	}
	return out
}

func listKernelVPNDst(ctx context.Context) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "nft", "-j", "list", "set", "inet", "brain", "vpn_dst").Output()
}

func execNFTScript(ctx context.Context, script string) error {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft apply: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
