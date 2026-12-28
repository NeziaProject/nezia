// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/ulm"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/smartentry"
)

const (
	probeCacheTTL      = 15 * time.Minute
	probeCacheShortTTL = 30 * time.Second
	probeFetchTimeout  = 10 * time.Second
)

type probeCacheEntry struct {
	comp      *ulm.CompiledResult
	expiresAt time.Time
}

type probeULMCache struct {
	mu      sync.Mutex
	entries map[string]probeCacheEntry
	fetcher *smartentry.Fetcher
}

func newProbeULMCache(dataDir string) *probeULMCache {
	cacheDir := filepath.Join(strings.TrimSpace(dataDir), "ulm-cache")
	if strings.TrimSpace(dataDir) == "" {
		cacheDir = ""
	}
	return &probeULMCache{
		entries: make(map[string]probeCacheEntry),
		fetcher: smartentry.NewFetcher(cacheDir, 0),
	}
}

func (s *Server) compileSmartEntryForProbe(ctx context.Context, pol *fleet.SmartEntryPolicy) (*ulm.CompiledResult, error) {
	if s.probeCache == nil {
		s.probeCache = newProbeULMCache(s.cfg.DataDir)
	}
	key := probePolicyCacheKey(pol)
	now := time.Now()

	s.probeCache.mu.Lock()
	if ent, ok := s.probeCache.entries[key]; ok && now.Before(ent.expiresAt) {
		s.probeCache.mu.Unlock()
		return ent.comp, nil
	}
	fetcher := s.probeCache.fetcher
	s.probeCache.mu.Unlock()

	var (
		sources   []ulm.ListSource
		fetchErrs []string
	)
	hasExternal := len(pol.EnabledLists) > 0
	if !hasExternal {
		for _, ext := range pol.ExternalLists {
			if ext.Enabled && strings.TrimSpace(ext.URL) != "" {
				hasExternal = true
				break
			}
		}
	}
	if hasExternal && fetcher != nil {
		fctx, cancel := context.WithTimeout(ctx, probeFetchTimeout)
		defer cancel()
		agentPol := &agentv1.SmartEntryPolicy{
			EnabledLists: pol.EnabledLists,
		}
		for _, ext := range pol.ExternalLists {
			agentPol.ExternalLists = append(agentPol.ExternalLists, agentv1.ExternalListSpec{
				ID:      ext.ID,
				Name:    ext.Name,
				URL:     ext.URL,
				RouteID: uint32(ext.RouteID),
				Enabled: ext.Enabled,
			})
		}
		sources, fetchErrs = fetcher.FetchPolicySources(fctx, agentPol)
	}

	comp, err := ulm.Compile(ctx, sources, pol.CustomVPN, pol.CustomBypass)
	if err != nil {
		return nil, err
	}
	ttl := probeCacheTTL
	if len(fetchErrs) > 0 {
		ttl = probeCacheShortTTL
	}
	s.probeCache.mu.Lock()
	if len(s.probeCache.entries) > 32 {
		clear(s.probeCache.entries)
	}
	s.probeCache.entries[key] = probeCacheEntry{comp: comp, expiresAt: now.Add(ttl)}
	s.probeCache.mu.Unlock()
	return comp, nil
}

func probePolicyCacheKey(pol *fleet.SmartEntryPolicy) string {
	raw, _ := json.Marshal(struct {
		E []string           `json:"e"`
		X []ulm.ExternalList `json:"x"`
		V []string           `json:"v"`
		B []string           `json:"b"`
	}{pol.EnabledLists, pol.ExternalLists, pol.CustomVPN, pol.CustomBypass})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

func matchCompiledIPv4(ipOrCIDR string, comp *ulm.CompiledResult) (route, list string) {
	var addr netip.Addr
	if pfx, err := netip.ParsePrefix(ipOrCIDR); err == nil {
		addr = pfx.Addr()
	} else if a, aErr := netip.ParseAddr(ipOrCIDR); aErr == nil {
		addr = a
	} else {
		return "direct", ""
	}
	for _, raw := range comp.BypassCIDRs {
		if pfx, pErr := netip.ParsePrefix(raw); pErr == nil && pfx.Contains(addr) {
			return "bypass", "cidr:bypass"
		}
	}
	for _, raw := range comp.VPNCIDRs {
		if pfx, pErr := netip.ParsePrefix(raw); pErr == nil && pfx.Contains(addr) {
			return "vpn", "cidr:vpn"
		}
	}
	return "direct", ""
}
