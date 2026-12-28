// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
)

var (
	reUplinkName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)
	reFWMark     = regexp.MustCompile(`^(0x[0-9a-fA-F]{1,8}|[1-9]\d{0,9})$`)
)

// UplinkSpec declares one backbone Exit tunnel on a Smart Entry node (F-04).
// Zero-Trust invariant: Entry private keys are generated on-host and never stored in SQLite.
type UplinkSpec struct {
	Name           string          `json:"name"`
	ExitNodeID     string          `json:"exit_node_id,omitempty"`
	ExitIfaceName  string          `json:"exit_iface_name,omitempty"`
	Priority       int             `json:"priority"`
	Managed        bool            `json:"managed"`
	Enabled        bool            `json:"enabled"`
	HealthTarget   string          `json:"health_target,omitempty"`
	AssignedIP     string          `json:"assigned_ip,omitempty"`
	ExitEndpoint   string          `json:"exit_endpoint,omitempty"`
	ExitPublicKey  string          `json:"exit_public_key,omitempty"`
	PresharedKey   string          `json:"preshared_key,omitempty"`
	AWGParams      json.RawMessage `json:"awg_params,omitempty"`
	EntryPublicKey string          `json:"entry_public_key,omitempty"`
	ExitPeerID     string          `json:"exit_peer_id,omitempty"`
}

// UplinksPolicy declares Multi-Exit backbone routing (table 100) and failover parameters (F-04).
type UplinksPolicy struct {
	Enabled          bool         `json:"enabled"`
	Mode             string       `json:"mode"`
	ManualActive     string       `json:"manual_active,omitempty"`
	RoutingTable     int          `json:"routing_table"`
	FWMark           string       `json:"fwmark"`
	KillSwitch       bool         `json:"kill_switch"`
	CheckIntervalSec int          `json:"check_interval_sec"`
	FailThreshold    int          `json:"fail_threshold"`
	RecoverThreshold int          `json:"recover_threshold"`
	Uplinks          []UplinkSpec `json:"uplinks,omitempty"`
}

// UplinkStatus captures live health, RTT, and on-host public key reported by the Entry agent.
type UplinkStatus struct {
	Name             string `json:"name"`
	ExitNodeID       string `json:"exit_node_id,omitempty"`
	Priority         int    `json:"priority"`
	State            string `json:"state"`
	Active           bool   `json:"active"`
	RTTMs            int    `json:"rtt_ms,omitempty"`
	LastHandshakeSec int64  `json:"last_handshake_sec,omitempty"`
	PublicKey        string `json:"public_key,omitempty"`
	LastError        string `json:"last_error,omitempty"`
}

// UplinksReport is the latest observed Multi-Exit status reported by a Smart Entry agent.
type UplinksReport struct {
	Enabled          bool           `json:"enabled"`
	Mode             string         `json:"mode"`
	ActiveUplink     string         `json:"active_uplink,omitempty"`
	KillSwitchActive bool           `json:"kill_switch_active"`
	LastSwitchAt     string         `json:"last_switch_at,omitempty"`
	Failovers24h     int            `json:"failovers_24h,omitempty"`
	Uplinks          []UplinkStatus `json:"uplinks,omitempty"`
}

// UplinksSettingKey returns the system_settings key storing nodeID's UplinksPolicy.
func UplinksSettingKey(nodeID string) string { return "uplinks_policy:" + nodeID }

// UplinksReportSettingKey returns the system_settings key storing nodeID's latest UplinksReport.
func UplinksReportSettingKey(nodeID string) string { return "uplinks_report:" + nodeID }

// NormalizeUplinksPolicy validates and applies safe defaults to an UplinksPolicy.
func NormalizeUplinksPolicy(in *UplinksPolicy) (*UplinksPolicy, error) {
	if in == nil {
		return &UplinksPolicy{
			Mode: "auto", RoutingTable: 100, FWMark: "0x10", KillSwitch: true,
			CheckIntervalSec: 10, FailThreshold: 3, RecoverThreshold: 2,
		}, nil
	}
	out := *in
	out.Mode = strings.ToLower(strings.TrimSpace(out.Mode))
	if out.Mode != "manual" {
		out.Mode = "auto"
	}
	if out.RoutingTable <= 0 || out.RoutingTable > 252 {
		out.RoutingTable = 100
	}
	out.FWMark = strings.TrimSpace(out.FWMark)
	if out.FWMark == "" {
		out.FWMark = "0x10"
	} else {
		v, pErr := strconv.ParseUint(out.FWMark, 0, 32)
		if !reFWMark.MatchString(out.FWMark) || pErr != nil || v == 0 {
			return nil, fmt.Errorf("invalid fwmark %q", out.FWMark)
		}
	}
	if out.CheckIntervalSec < 3 {
		out.CheckIntervalSec = 10
	}
	if out.FailThreshold < 1 {
		out.FailThreshold = 3
	}
	if out.RecoverThreshold < 1 {
		out.RecoverThreshold = 2
	}
	seen := make(map[string]bool, len(out.Uplinks))
	cleaned := make([]UplinkSpec, 0, len(out.Uplinks))
	for i := range out.Uplinks {
		u := out.Uplinks[i]
		u.Name = strings.TrimSpace(u.Name)
		if !reUplinkName.MatchString(u.Name) {
			return nil, fmt.Errorf("invalid uplink interface name %q", u.Name)
		}
		if seen[u.Name] {
			return nil, fmt.Errorf("duplicate uplink name %q", u.Name)
		}
		seen[u.Name] = true
		if u.Priority <= 0 {
			u.Priority = len(cleaned) + 1
		}
		cleaned = append(cleaned, u)
	}
	sort.Slice(cleaned, func(i, j int) bool {
		if cleaned[i].Priority != cleaned[j].Priority {
			return cleaned[i].Priority < cleaned[j].Priority
		}
		return cleaned[i].Name < cleaned[j].Name
	})
	out.Uplinks = cleaned
	return &out, nil
}

// GetUplinksPolicy loads the configured UplinksPolicy for nodeID (or nil if unconfigured).
func (s *Service) GetUplinksPolicy(ctx context.Context, nodeID string) *UplinksPolicy {
	raw := s.settingValue(ctx, UplinksSettingKey(nodeID))
	if raw == "" {
		return nil
	}
	var pol UplinksPolicy
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return nil
	}
	return &pol
}

// SaveUplinksPolicy persists a validated UplinksPolicy and bumps nodeID's desired_generation.
func (s *Service) SaveUplinksPolicy(ctx context.Context, nodeID string, pol *UplinksPolicy) (*UplinksPolicy, int64, error) {
	clean, err := NormalizeUplinksPolicy(pol)
	if err != nil {
		return nil, 0, err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, 0, err
	}
	if upErr := s.Store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   UplinksSettingKey(nodeID),
		Value: string(raw),
	}); upErr != nil {
		return nil, 0, upErr
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, nodeID)
	return clean, gen, err
}

// GetUplinksReport loads the last reported Multi-Exit telemetry for nodeID.
func (s *Service) GetUplinksReport(ctx context.Context, nodeID string) *UplinksReport {
	raw := s.settingValue(ctx, UplinksReportSettingKey(nodeID))
	if raw == "" {
		return nil
	}
	var rep UplinksReport
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		return nil
	}
	return &rep
}

func (s *Service) ingestUplinksReport(ctx context.Context, node *domain.Node, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var next UplinksReport
	if err := json.Unmarshal(raw, &next); err != nil {
		return
	}
	prev := s.GetUplinksReport(ctx, node.ID)
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   UplinksReportSettingKey(node.ID),
		Value: string(raw),
	})

	// Complete Zero-Trust on-host keygen handshakes for newly provisioned uplinks.
	s.reconcileUplinkPublicKeys(ctx, node, &next)

	if prev == nil || !next.Enabled {
		return
	}
	if next.ActiveUplink != prev.ActiveUplink && (prev.ActiveUplink != "" || prev.KillSwitchActive) {
		s.notifyUplinkTransition(ctx, node, prev.ActiveUplink, next.ActiveUplink, next.KillSwitchActive, next.Uplinks)
	}
}

func (s *Service) notifyUplinkTransition(ctx context.Context, node *domain.Node, prevActive, nextActive string, killSwitch bool, items []UplinkStatus) {
	isPrimary := len(items) > 0 && items[0].Name == nextActive && nextActive != ""
	fromLabel := prevActive
	if fromLabel == "" {
		fromLabel = "kill-switch"
	}
	switch {
	case nextActive == "" && killSwitch:
		msg := fmt.Sprintf("Node %s: ALL backbone uplinks DOWN (was %s) — blackhole kill-switch active", node.Name, fromLabel)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{NodeID: node.ID, Severity: severityCrit, Kind: "uplink_failover", Message: msg})
		s.emit(&plugins.Event{Type: "uplink.failover", NodeID: node.ID, Severity: severityCrit, Message: msg})
	case isPrimary:
		msg := fmt.Sprintf("Node %s: primary uplink %s recovered (switched from %s)", node.Name, nextActive, fromLabel)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{NodeID: node.ID, Severity: severityInfo, Kind: "uplink_recovered", Message: msg})
		s.emit(&plugins.Event{Type: "uplink.recovered", NodeID: node.ID, Severity: severityInfo, Message: msg})
	default:
		msg := fmt.Sprintf("Node %s: backbone failover %s -> %s", node.Name, fromLabel, nextActive)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{NodeID: node.ID, Severity: "warn", Kind: "uplink_failover", Message: msg})
		s.emit(&plugins.Event{Type: "uplink.failover", NodeID: node.ID, Severity: "warn", Message: msg})
	}
}
