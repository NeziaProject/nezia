// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/core/ulm"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	defaultDirectUpstreams = "https://common.dot.dns.yandex.net/dns-query,77.88.8.8:53,77.88.8.1:53"
	defaultVPNUpstreams    = "https://1.1.1.1/dns-query,https://8.8.8.8/dns-query,tls://1.1.1.1:853"
	defaultVPNFWMarkInt    = 0x10
)

// Coordinator orchestrates the embedded Go DNS proxy, ULM list fetching/compilation,
// periodic auto-sync, and non-destructive `table inet brain` nftables updates (F-05).
type Coordinator struct {
	log      *slog.Logger
	fetcher  *Fetcher
	injector IPSetInjector
	dns      *DNSServer
	directUp *UpstreamPool
	vpnUp    *UpstreamPool

	mu            sync.RWMutex
	policy        *agentv1.SmartEntryPolicy
	uplinkIfaces  []string
	lastNonce     string
	lastSyncAt    time.Time
	lastSyncErr   string
	vpnDomains    int
	bypassDomains int
	vpnCIDRs      int
	bypassCIDRs   int
	listCounts    map[string]int
	brainActive   bool
	cancelLoop    context.CancelFunc
}

// NewCoordinator constructs a Mode B Smart Entry dataplane coordinator.
func NewCoordinator(log *slog.Logger) *Coordinator {
	direct := NewUpstreamPool(strings.Split(defaultDirectUpstreams, ","), 0, nil)
	vpnUp := NewUpstreamPool(strings.Split(defaultVPNUpstreams, ","), defaultVPNFWMarkInt, nil)
	inj := NewNFTInjector()
	return &Coordinator{
		log:      log,
		fetcher:  NewFetcher(defaultULMCacheDir, 0),
		injector: inj,
		directUp: direct,
		vpnUp:    vpnUp,
		dns:      NewDNSServer(direct, vpnUp, inj, log),
	}
}

// Apply reconciles SmartEntryPolicy (and uplink interface names for NAT masquerade) on the host.
func (c *Coordinator) Apply(ctx context.Context, pol *agentv1.SmartEntryPolicy, uplinkIfaces []string) error {
	if pol == nil || !pol.Enabled {
		c.Stop()
		c.mu.RLock()
		wasActive := c.brainActive
		c.mu.RUnlock()
		// P0-6: NEVER delete a foreign legacy `table inet brain` unless Nezia owns it.
		if pol != nil && (wasActive || ownsBrainNFT()) {
			DeleteBrainNFT(ctx)
		}
		c.mu.Lock()
		c.policy = pol
		c.brainActive = false
		c.mu.Unlock()
		return nil
	}

	if len(pol.DirectUpstreams) > 0 {
		c.directUp.SetEndpoints(pol.DirectUpstreams)
	} else {
		c.directUp.SetEndpoints(strings.Split(defaultDirectUpstreams, ","))
	}
	if len(pol.VPNUpstreams) > 0 {
		c.vpnUp.SetEndpoints(pol.VPNUpstreams)
	} else {
		c.vpnUp.SetEndpoints(strings.Split(defaultVPNUpstreams, ","))
	}
	c.dns.SetBlockVPNAAAA(pol.BlockVPNAAAA)

	dnsPort := pol.DNSPort
	if dnsPort <= 0 || dnsPort > 65535 {
		dnsPort = 5353
	}
	clientIfaces := pol.ClientIfaces
	if len(clientIfaces) == 0 {
		clientIfaces = []string{"awg0"}
	}
	listenAddrs := resolveClientDNSListenAddrs(clientIfaces, dnsPort)
	if err := c.dns.EnsureListening(listenAddrs); err != nil {
		return fmt.Errorf("start embedded Go DNS on %v: %w", listenAddrs, err)
	}

	c.mu.Lock()
	c.policy = pol
	c.uplinkIfaces = append([]string(nil), uplinkIfaces...)
	c.lastNonce = pol.SyncNonce
	if c.cancelLoop != nil {
		c.cancelLoop()
	}
	loopCtx, cancel := context.WithCancel(context.Background())
	c.cancelLoop = cancel
	c.mu.Unlock()

	// Start periodic syncLoop regardless of transient initial SyncNow failure (M-22).
	go c.syncLoop(loopCtx)
	return c.SyncNow(ctx)
}

// Stop shuts down the background sync loop and embedded Go DNS server.
func (c *Coordinator) Stop() {
	c.mu.Lock()
	cancel := c.cancelLoop
	c.cancelLoop = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.dns.Stop()
}

// SyncNow downloads enabled catalog & external lists, compiles the ULM RadixEngine,
// hot-swaps the DNS engine with 0 ms downtime, and updates `table inet brain` non-destructively.
func (c *Coordinator) SyncNow(ctx context.Context) error {
	c.mu.RLock()
	pol := c.policy
	uplinks := append([]string(nil), c.uplinkIfaces...)
	c.mu.RUnlock()
	if pol == nil || !pol.Enabled {
		return nil
	}

	sources, fetchErrs := c.fetcher.FetchPolicySources(ctx, pol)
	compiled, err := ulm.Compile(ctx, sources, pol.CustomVPN, pol.CustomBypass)
	if err != nil {
		c.recordSyncError(err.Error())
		return err
	}
	c.dns.SwapEngine(compiled.Engine)

	clientIfaces := pol.ClientIfaces
	if len(clientIfaces) == 0 {
		clientIfaces = []string{"awg0"}
	}
	dnsPort := pol.DNSPort
	if dnsPort <= 0 {
		dnsPort = 5353
	}
	nftErr := ApplyBrainNFT(ctx, &BrainNFTConfig{
		ClientIfaces: clientIfaces,
		UplinkIfaces: uplinks,
		WANInterface: detectDefaultWAN(ctx),
		DNSPort:      dnsPort,
		BlockDoT:     pol.BlockDoT,
		FWMark:       brainRouteMk,
	}, compiled.VPNCIDRs, compiled.BypassCIDRs, c.log)
	if seeder, ok := c.injector.(interface{ SyncFromKernel(context.Context) int }); ok {
		seeder.SyncFromKernel(ctx)
	}

	syncErrMsg := strings.Join(fetchErrs, "; ")
	if nftErr != nil {
		if syncErrMsg != "" {
			syncErrMsg += "; "
		}
		syncErrMsg += nftErr.Error()
	}

	c.mu.Lock()
	c.lastSyncAt = time.Now().UTC()
	c.lastSyncErr = syncErrMsg
	c.vpnDomains = compiled.VPNDomains
	c.bypassDomains = compiled.BypassDomains
	c.vpnCIDRs = len(compiled.VPNCIDRs)
	c.bypassCIDRs = len(compiled.BypassCIDRs)
	c.listCounts = compiled.PerListCounts
	c.brainActive = nftErr == nil
	c.mu.Unlock()
	return nftErr
}

// Snapshot returns the live SmartEntryStatus reported to Control Plane.
func (c *Coordinator) Snapshot() *agentv1.SmartEntryStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.policy == nil {
		return nil
	}
	totalQ, hitPct, recent := c.dns.Stats()
	st := &agentv1.SmartEntryStatus{
		Enabled:         c.policy.Enabled,
		DNSRunning:      c.dns.Running(),
		DNSListenAddr:   c.dns.ListenAddr(),
		BrainNFTActive:  c.brainActive,
		QueriesTotal:    totalQ,
		CacheHitPct:     hitPct,
		VPNDomains:      c.vpnDomains,
		BypassDomains:   c.bypassDomains,
		VPNCIDRs:        c.vpnCIDRs,
		BypassCIDRs:     c.bypassCIDRs,
		VPNDstLiveCount: c.injector.LiveCount(),
		LastSyncError:   c.lastSyncErr,
		ListCounts:      c.listCounts,
		RecentQueries:   recent,
	}
	if !c.lastSyncAt.IsZero() {
		st.LastSyncAt = c.lastSyncAt.Format(time.RFC3339)
	}
	return st
}

func (c *Coordinator) syncLoop(ctx context.Context) {
	for {
		hours := 24
		c.mu.RLock()
		if c.policy != nil && c.policy.SyncIntervalHours >= 1 {
			hours = c.policy.SyncIntervalHours
		}
		c.mu.RUnlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(hours) * time.Hour):
			_ = c.SyncNow(ctx)
		}
	}
}

func (c *Coordinator) recordSyncError(msg string) {
	c.mu.Lock()
	c.lastSyncErr = msg
	c.mu.Unlock()
}
