// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package fleet implements Management Plane desired-state synthesis, zero-downtime
// adopt-v1/Safe-Merge ingestion, and agent report processing (ADR-0005/0011).
package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// DesiredPeer is one AWG peer in the /agent/v1 desired-state payload.
type DesiredPeer struct {
	PublicKey    string `json:"public_key"`
	AllowedIPs   string `json:"allowed_ips"`
	PresharedKey string `json:"preshared_key,omitempty"`
}

// DesiredXrayClient is one Xray client entry in desired-state.
type DesiredXrayClient struct {
	ID       string `json:"id,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Email    string `json:"email,omitempty"`
}

// DesiredContainer describes one VPN instance managed on a node.
type DesiredContainer struct {
	Name         string              `json:"name"`
	Protocol     string              `json:"protocol"`
	Engine       string              `json:"engine,omitempty"`
	SafeMerge    bool                `json:"safe_merge,omitempty"`
	ServerConfig json.RawMessage     `json:"server_config,omitempty"`
	Peers        []DesiredPeer       `json:"peers,omitempty"`
	Clients      []DesiredXrayClient `json:"clients,omitempty"`
}

// DesiredRelay is one Mode A L4 nftables forwarding rule.
type DesiredRelay struct {
	ID         int64  `json:"id"`
	RuleUID    string `json:"rule_uid,omitempty"`
	Protocol   string `json:"protocol"`
	ListenPort int    `json:"listen_port"`
	TargetHost string `json:"target_host"`
	TargetPort int    `json:"target_port"`
}

// DesiredState is the ADR-0005 declarative payload delivered to agents.
type DesiredState struct {
	SchemaVersion      string             `json:"schema_version"`
	NodeID             string             `json:"node_id"`
	Generation         int64              `json:"generation"`
	HardeningProfile   string             `json:"hardening_profile,omitempty"`
	TargetAgentVersion string             `json:"target_agent_version,omitempty"`
	SetupAWG           *AWGSetupSpec      `json:"setup_awg,omitempty"`
	SafeMerge          bool               `json:"safe_merge,omitempty"`
	Containers         []DesiredContainer `json:"containers"`
	Relays             []DesiredRelay     `json:"relays,omitempty"`
	State              string             `json:"state"`
}

// Service orchestrates fleet desired-state generation and report ingestion.
type Service struct {
	Store store.Store
	Bus   *plugins.Bus

	snapMu   sync.Mutex
	lastSnap map[string]time.Time
}

// BuildDesiredState constructs the declarative desired-state and ETag for node.
func (s *Service) BuildDesiredState(ctx context.Context, node *domain.Node) (*DesiredState, string, error) {
	peers, _, err := s.Store.ListPeers(ctx, &store.PeerFilter{NodeID: node.ID, Limit: 500})
	if err != nil {
		return nil, "", fmt.Errorf("list peers for node %s: %w", node.Name, err)
	}

	awgIfaceCount := 0
	if ifaces, iErr := s.Store.ListNodeInterfaces(ctx, node.ID); iErr == nil {
		for i := range ifaces {
			if ifaces[i].Protocol == domain.ProtocolAWG {
				awgIfaceCount++
			}
		}
	}
	primaryAWGIface := primaryAWGInterfaceName(node.AWGServerConfig)

	awgPeers := make([]DesiredPeer, 0, len(peers))
	xrayClients := make([]DesiredXrayClient, 0)
	for i := range peers {
		p := &peers[i]
		if p.Status != domain.PeerStatusActive && p.Status != domain.PeerStatusProvisioning {
			continue
		}
		if p.Protocol == domain.ProtocolXray {
			xrayClients = append(xrayClients, DesiredXrayClient{ID: p.ClientID, Email: p.Name})
			continue
		}
		if awgIfaceCount > 1 && p.InterfaceName != "" && p.InterfaceName != primaryAWGIface {
			continue
		}
		allowed := p.AllowedIPs
		if strings.TrimSpace(p.RoutedCIDRs) != "" && allowed != "" {
			allowed = allowed + ", " + strings.TrimSpace(p.RoutedCIDRs)
		}
		awgPeers = append(awgPeers, DesiredPeer{
			PublicKey:    p.PublicKey,
			AllowedIPs:   allowed,
			PresharedKey: p.PresharedKey,
		})
	}

	containers := make([]DesiredContainer, 0, 2)
	if len(node.AWGServerConfig) > 0 {
		containers = append(containers, DesiredContainer{
			Name:         containerNameFromConfig(node.AWGServerConfig, "awg"),
			Protocol:     "awg",
			Engine:       string(node.Engine),
			SafeMerge:    node.SafeMerge,
			ServerConfig: node.AWGServerConfig,
			Peers:        awgPeers,
		})
	}
	if len(node.XrayServerConfig) > 0 {
		containers = append(containers, DesiredContainer{
			Name:         containerNameFromConfig(node.XrayServerConfig, "xray"),
			Protocol:     "xray",
			Engine:       string(node.Engine),
			SafeMerge:    node.SafeMerge,
			ServerConfig: node.XrayServerConfig,
			Clients:      xrayClients,
		})
	}

	relays, err := s.buildRelayRules(ctx, node.ID, node.Role)
	if err != nil {
		return nil, "", err
	}

	state := "active"
	if node.Status == domain.NodeStatusDraining {
		state = "draining"
	}
	targetAgentVer := s.pendingAgentUpgrade(ctx, node)
	setupAWG := s.pendingAWGSetup(ctx, node)
	ds := &DesiredState{
		SchemaVersion:      "1.0",
		NodeID:             node.Name,
		Generation:         node.DesiredGeneration,
		HardeningProfile:   node.HardeningProfile,
		TargetAgentVersion: targetAgentVer,
		SetupAWG:           setupAWG,
		SafeMerge:          node.SafeMerge,
		Containers:         containers,
		Relays:             relays,
		State:              state,
	}
	etag := strconv.FormatInt(node.DesiredGeneration, 10)
	if state == "draining" {
		etag += "-draining"
	}
	if targetAgentVer != "" {
		etag += "-upg-" + targetAgentVer
	}
	if setupAWG != nil {
		etag += "-awg-" + setupAWG.RequestID
	}
	return ds, etag, nil
}

func containerNameFromConfig(raw json.RawMessage, fallback string) string {
	var cfg struct {
		Container string `json:"container"`
	}
	if err := json.Unmarshal(raw, &cfg); err == nil && strings.TrimSpace(cfg.Container) != "" {
		return strings.TrimSpace(cfg.Container)
	}
	return fallback
}

func (s *Service) buildRelayRules(ctx context.Context, relayNodeID string, role domain.NodeRole) ([]DesiredRelay, error) {
	all, err := s.Store.ListRelays(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []DesiredRelay
	var idx int64
	for i := range all {
		r := &all[i]
		if !r.Enabled || r.RelayNodeID == nil || *r.RelayNodeID != relayNodeID {
			continue
		}
		targetNode, err := s.Store.GetNodeByID(ctx, r.TargetNodeID)
		if err != nil {
			continue
		}
		targetHost := extractHost(targetNode.Endpoint)
		if targetHost == "" {
			continue
		}
		idx++
		out = append(out, DesiredRelay{
			ID:         idx,
			RuleUID:    r.ID,
			Protocol:   string(r.Protocol),
			ListenPort: r.ListenPort,
			TargetHost: targetHost,
			TargetPort: r.TargetPort,
		})
	}
	if len(out) == 0 && role == domain.NodeRoleRelay {
		return []DesiredRelay{}, nil
	}
	return out, nil
}

func extractHost(endpoint string) string {
	s := strings.TrimSpace(endpoint)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	if host, _, ok := strings.Cut(s, ":"); ok {
		return host
	}
	return s
}

func (s *Service) emit(ev *plugins.Event) {
	if s.Bus != nil {
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Now().UTC()
		}
		s.Bus.Publish(ev)
	}
}
