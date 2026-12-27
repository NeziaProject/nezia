// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/ulm"
)

// SmartEntryPolicy declares Mode B Smart Entry routing, embedded Go DNS, and ULM lists (F-05).
type SmartEntryPolicy struct {
	Enabled           bool               `json:"enabled"`
	ClientIfaces      []string           `json:"client_ifaces,omitempty"`
	DNSPort           int                `json:"dns_port,omitempty"`
	BlockDoT          bool               `json:"block_dot"`
	BlockVPNAAAA      bool               `json:"block_vpn_aaaa"`
	DirectUpstreams   []string           `json:"direct_upstreams,omitempty"`
	VPNUpstreams      []string           `json:"vpn_upstreams,omitempty"`
	EnabledLists      []string           `json:"enabled_lists,omitempty"`
	ExternalLists     []ulm.ExternalList `json:"external_lists,omitempty"`
	CustomVPN         []string           `json:"custom_vpn,omitempty"`
	CustomBypass      []string           `json:"custom_bypass,omitempty"`
	SyncIntervalHours int                `json:"sync_interval_hours,omitempty"`
	SyncNonce         string             `json:"sync_nonce,omitempty"`
}

// SmartEntryStatus mirrors the live Smart Entry report stored on the Control Plane.
type SmartEntryStatus struct {
	Enabled         bool            `json:"enabled"`
	DNSRunning      bool            `json:"dns_running"`
	DNSListenAddr   string          `json:"dns_listen_addr,omitempty"`
	BrainNFTActive  bool            `json:"brain_nft_active"`
	QueriesTotal    int64           `json:"queries_total"`
	CacheHitPct     float64         `json:"cache_hit_pct"`
	VPNDomains      int             `json:"vpn_domains"`
	BypassDomains   int             `json:"bypass_domains"`
	VPNCIDRs        int             `json:"vpn_cidrs"`
	BypassCIDRs     int             `json:"bypass_cidrs"`
	VPNDstLiveCount int             `json:"vpn_dst_live_count"`
	LastSyncAt      string          `json:"last_sync_at,omitempty"`
	LastSyncError   string          `json:"last_sync_error,omitempty"`
	ListCounts      map[string]int  `json:"list_counts,omitempty"`
	RecentQueries   json.RawMessage `json:"recent_queries,omitempty"`
}

// SmartEntrySettingKey returns the system_settings key storing nodeID's SmartEntryPolicy.
func SmartEntrySettingKey(nodeID string) string { return "smart_entry_policy:" + nodeID }

// SmartEntryStatusSettingKey returns the system_settings key storing nodeID's latest SmartEntryStatus.
func SmartEntryStatusSettingKey(nodeID string) string { return "smart_entry_status:" + nodeID }

// DefaultSmartEntryPolicy returns a sensible disabled baseline with Amnis default curated lists.
func DefaultSmartEntryPolicy() *SmartEntryPolicy {
	return &SmartEntryPolicy{
		Enabled:           false,
		DNSPort:           5353,
		BlockDoT:          true,
		BlockVPNAAAA:      true,
		EnabledLists:      ulm.DefaultEnabledCatalogIDs(),
		SyncIntervalHours: 24,
	}
}

// NormalizeSmartEntryPolicy validates and canonicalizes a SmartEntryPolicy.
func NormalizeSmartEntryPolicy(in *SmartEntryPolicy) (*SmartEntryPolicy, error) {
	if in == nil {
		return DefaultSmartEntryPolicy(), nil
	}
	out := *in
	if out.DNSPort <= 0 || out.DNSPort > 65535 {
		out.DNSPort = 5353
	}
	if out.SyncIntervalHours < 1 || out.SyncIntervalHours > 168 {
		out.SyncIntervalHours = 24
	}
	seenLists := make(map[string]bool)
	cleanLists := make([]string, 0, len(out.EnabledLists))
	for _, id := range out.EnabledLists {
		id = strings.TrimSpace(id)
		if item, ok := ulm.LookupCatalogItem(id); ok && !seenLists[item.ID] {
			seenLists[item.ID] = true
			cleanLists = append(cleanLists, item.ID)
		}
	}
	out.EnabledLists = cleanLists

	cleanExt := make([]ulm.ExternalList, 0, len(out.ExternalLists))
	for i, ext := range out.ExternalLists {
		normURL, err := ulm.ValidateExternalURL(ext.URL)
		if err != nil {
			return nil, fmt.Errorf("external list %q: %w", ext.Name, err)
		}
		ext.URL = normURL
		ext.Name = strings.TrimSpace(ext.Name)
		if ext.Name == "" {
			ext.Name = fmt.Sprintf("Custom List #%d", i+1)
		}
		ext.ID = strings.TrimSpace(ext.ID)
		if ext.ID == "" {
			ext.ID = fmt.Sprintf("custom-%d", i+1)
		}
		if ext.RouteID != ulm.RouteBypass {
			ext.RouteID = ulm.RouteVPN
		}
		cleanExt = append(cleanExt, ext)
	}
	out.ExternalLists = cleanExt
	out.CustomVPN = cleanCustomEntries(out.CustomVPN)
	out.CustomBypass = cleanCustomEntries(out.CustomBypass)
	return &out, nil
}

// GetSmartEntryPolicy loads the SmartEntryPolicy for nodeID (nil if never configured).
func (s *Service) GetSmartEntryPolicy(ctx context.Context, nodeID string) *SmartEntryPolicy {
	raw := s.settingValue(ctx, SmartEntrySettingKey(nodeID))
	if raw == "" {
		return nil
	}
	var pol SmartEntryPolicy
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return nil
	}
	return &pol
}

// SaveSmartEntryPolicy persists a validated SmartEntryPolicy and bumps nodeID's desired_generation.
func (s *Service) SaveSmartEntryPolicy(ctx context.Context, nodeID string, pol *SmartEntryPolicy) (*SmartEntryPolicy, int64, error) {
	clean, err := NormalizeSmartEntryPolicy(pol)
	if err != nil {
		return nil, 0, err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, 0, err
	}
	if upErr := s.Store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   SmartEntrySettingKey(nodeID),
		Value: string(raw),
	}); upErr != nil {
		return nil, 0, upErr
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, nodeID)
	return clean, gen, err
}

// GetSmartEntryStatus loads the last reported SmartEntryStatus for nodeID.
func (s *Service) GetSmartEntryStatus(ctx context.Context, nodeID string) *SmartEntryStatus {
	raw := s.settingValue(ctx, SmartEntryStatusSettingKey(nodeID))
	if raw == "" {
		return nil
	}
	var st SmartEntryStatus
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil
	}
	return &st
}

func (s *Service) ingestSmartEntryReport(ctx context.Context, node *domain.Node, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var next SmartEntryStatus
	if err := json.Unmarshal(raw, &next); err != nil {
		return
	}
	prev := s.GetSmartEntryStatus(ctx, node.ID)
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   SmartEntryStatusSettingKey(node.ID),
		Value: string(raw),
	})
	if next.LastSyncError != "" && (prev == nil || prev.LastSyncError != next.LastSyncError) {
		msg := fmt.Sprintf("Node %s Smart Entry ULM sync warning: %s", node.Name, next.LastSyncError)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: "warn", Kind: "smartentry_sync_warn", Message: msg,
		})
		s.emit(&plugins.Event{Type: "smartentry.sync_failed", NodeID: node.ID, Severity: "warn", Message: msg})
	}
}

func cleanCustomEntries(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
