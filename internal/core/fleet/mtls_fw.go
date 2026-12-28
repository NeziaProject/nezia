// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// MTLSFirewallPolicy defines the nftables allowlist enforced by the local CP agent on MTLSAddr (H-03).
type MTLSFirewallPolicy struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	AllowedIPs []string `json:"allowed_ips,omitempty"`
}

// PreAllowMTLSIP temporarily admits an IP address into the Control Plane mTLS allowlist
// during remote node enrolment so the newly installed agent can connect immediately.
func (s *Service) PreAllowMTLSIP(rawIP string, ttl time.Duration) {
	addr, ok := parseSingleIP(rawIP)
	if !ok {
		return
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	s.stateMu.Lock()
	if s.mtlsPreAllow == nil {
		s.mtlsPreAllow = make(map[string]time.Time)
	}
	s.mtlsPreAllow[addr] = time.Now().UTC().Add(ttl)
	s.stateMu.Unlock()
}

// SetMTLSAddr safely updates MTLSAddr under stateMu (M-28).
func (s *Service) SetMTLSAddr(addr string) {
	s.stateMu.Lock()
	s.MTLSAddr = addr
	s.stateMu.Unlock()
}

func (s *Service) getMTLSAddr() string {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.MTLSAddr
}

// CurrentMTLSFirewall returns the active mTLS firewall policy preview for the Control Plane node (F-01).
func (s *Service) CurrentMTLSFirewall(ctx context.Context) *MTLSFirewallPolicy {
	cpNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	if cpNodeID == "" {
		port, nonLoopback := parseNonLoopbackMTLSPort(s.getMTLSAddr())
		if !nonLoopback || port <= 0 {
			return nil
		}
		return &MTLSFirewallPolicy{Enabled: true, Port: port, AllowedIPs: s.collectMTLSAllowedIPs(ctx, "")}
	}
	node, err := s.Store.GetNodeByID(ctx, cpNodeID)
	if err != nil {
		return nil
	}
	return s.buildMTLSFirewall(ctx, node)
}

// buildMTLSFirewall builds the source-IP allowlist for the Control Plane host when MTLSAddr
// is bound to a non-loopback address. Remote nodes never receive this field.
func (s *Service) buildMTLSFirewall(ctx context.Context, node *domain.Node) *MTLSFirewallPolicy {
	port, nonLoopback := parseNonLoopbackMTLSPort(s.getMTLSAddr())
	if !nonLoopback || port <= 0 {
		return nil
	}
	cpNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	if cpNodeID == "" || cpNodeID != node.ID {
		return nil
	}
	return &MTLSFirewallPolicy{
		Enabled:    true,
		Port:       port,
		AllowedIPs: s.collectMTLSAllowedIPs(ctx, node.ID),
	}
}

func (s *Service) collectMTLSAllowedIPs(ctx context.Context, excludeNodeID string) []string {
	seen := make(map[string]bool)
	addHost := func(raw string) {
		h := extractHost(raw)
		if h == "" {
			return
		}
		if ip, ok := parseSingleIP(h); ok {
			seen[ip] = true
			return
		}
		// Best-effort resolve DNS endpoints stored on remote nodes with bounded 2s timeout.
		dnsCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, err := net.DefaultResolver.LookupIPAddr(dnsCtx, h)
		cancel()
		if err == nil {
			for _, ip := range ips {
				if a, aErr := netip.ParseAddr(ip.IP.String()); aErr == nil {
					seen[a.Unmap().String()] = true
				}
			}
		}
	}

	if nodes, err := s.Store.ListNodes(ctx); err == nil {
		for i := range nodes {
			if excludeNodeID != "" && nodes[i].ID == excludeNodeID {
				continue
			}
			addHost(nodes[i].Endpoint)
		}
	}

	now := time.Now().UTC()
	s.stateMu.Lock()
	for ip, exp := range s.mtlsPreAllow {
		if now.After(exp) {
			delete(s.mtlsPreAllow, ip)
			continue
		}
		seen[ip] = true
	}
	s.stateMu.Unlock()

	ips := make([]string, 0, len(seen))
	for ip := range seen {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	return ips
}

func parseNonLoopbackMTLSPort(mtlsAddr string) (port int, nonLoopback bool) {
	raw := strings.TrimSpace(mtlsAddr)
	if raw == "" {
		return 0, false
	}
	host, portStr, err := net.SplitHostPort(raw)
	if err != nil {
		return 0, false
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return 0, false
	}
	h := strings.TrimSpace(host)
	if h != "" && h != "0.0.0.0" && h != "::" {
		if a, aErr := netip.ParseAddr(h); aErr == nil && a.Unmap().IsLoopback() {
			return p, false
		}
		if strings.EqualFold(h, "localhost") {
			return p, false
		}
	}
	return p, true
}

func parseSingleIP(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return "", false
	}
	return a.Unmap().String(), true
}

func shortJSONHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil || len(b) == 0 {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}
