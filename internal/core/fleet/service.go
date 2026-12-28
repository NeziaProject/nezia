// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package fleet implements Management Plane desired-state synthesis, zero-downtime
// adopt-v1/Safe-Merge ingestion, and agent report processing (ADR-0005/0011).
package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
)

const (
	severityInfo = "info"
	severityCrit = "crit"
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
	SchemaVersion             string              `json:"schema_version"`
	NodeID                    string              `json:"node_id"`
	Generation                int64               `json:"generation"`
	HardeningProfile          string              `json:"hardening_profile,omitempty"`
	PublicDomain              string              `json:"public_domain,omitempty"`
	TargetAgentVersion        string              `json:"target_agent_version,omitempty"`
	TargetControlPlaneVersion string              `json:"target_cp_version,omitempty"`
	SetupAWG                  *AWGSetupSpec       `json:"setup_awg,omitempty"`
	HardenSSH                 *SSHHardenSpec      `json:"harden_ssh,omitempty"`
	MeshPolicy                *MeshPolicy         `json:"mesh_policy,omitempty"`
	MTLSFirewall              *MTLSFirewallPolicy `json:"mtls_firewall,omitempty"`
	PortACLs                  []PortACL           `json:"port_acls,omitempty"`
	UntrustedVPNIfaces        []string            `json:"untrusted_vpn_ifaces,omitempty"`
	RebindCP                  *RebindCPSpec       `json:"rebind_cp,omitempty"`
	Uplinks                   *UplinksPolicy      `json:"uplinks,omitempty"`
	SmartEntry                *SmartEntryPolicy   `json:"smart_entry,omitempty"`
	SafeMerge                 bool                `json:"safe_merge,omitempty"`
	Containers                []DesiredContainer  `json:"containers"`
	Relays                    []DesiredRelay      `json:"relays,omitempty"`
	State                     string              `json:"state"`
}

// Service orchestrates fleet desired-state generation and report ingestion.
type Service struct {
	Store        store.Store
	Sealer       *auth.Sealer
	Bus          *plugins.Bus
	CPInstanceID string
	MTLSAddr     string
	PublicDomain string

	snapMu       sync.Mutex
	lastSnap     map[string]time.Time
	stateMu      sync.Mutex
	errNodes     map[string]bool
	auditScores  map[string]string
	mtlsPreAllow map[string]time.Time
}

// BuildDesiredState constructs the declarative desired-state and ETag for node.
func (s *Service) BuildDesiredState(ctx context.Context, node *domain.Node) (*DesiredState, string, error) {
	peers, _, err := s.Store.ListPeers(ctx, &store.PeerFilter{NodeID: node.ID, Limit: 500})
	if err != nil {
		return nil, "", fmt.Errorf("list peers for node %s: %w", node.Name, err)
	}

	xrayClients := make([]DesiredXrayClient, 0)
	for i := range peers {
		p := &peers[i]
		if (p.Status == domain.PeerStatusActive || p.Status == domain.PeerStatusProvisioning) && p.Protocol == domain.ProtocolXray {
			xrayClients = append(xrayClients, DesiredXrayClient{ID: p.ClientID, Email: p.Name})
		}
	}

	containers := s.buildAWGContainers(ctx, node, peers)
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
	targetCPVer := s.pendingCPUpgrade(ctx, node)
	setupAWG := s.pendingAWGSetup(ctx, node)
	hardenSSH := s.pendingSSHHarden(ctx, node)
	meshPolicy := s.GetMeshPolicy(ctx, node.ID)
	mtlsFW := s.buildMTLSFirewall(ctx, node)
	portACLs := s.buildPortACLs(ctx, node.ID, setupAWG)
	rebindCP := s.pendingRebindCP(ctx, node)
	uplinksPol := s.GetUplinksPolicy(ctx, node.ID)
	untrustedIfaces := s.buildUntrustedVPNIfaces(ctx, node.ID, uplinksPol)
	smartEntryPol := s.GetSmartEntryPolicy(ctx, node.ID)
	pubDomain := ""
	if s.settingValue(ctx, SettingCPOTANodeID) == node.ID {
		pubDomain = strings.TrimSpace(s.PublicDomain)
	}
	ds := &DesiredState{
		SchemaVersion:             "1.0",
		NodeID:                    node.Name,
		Generation:                node.DesiredGeneration,
		HardeningProfile:          node.HardeningProfile,
		PublicDomain:              pubDomain,
		TargetAgentVersion:        targetAgentVer,
		TargetControlPlaneVersion: targetCPVer,
		SetupAWG:                  setupAWG,
		HardenSSH:                 hardenSSH,
		MeshPolicy:                meshPolicy,
		MTLSFirewall:              mtlsFW,
		PortACLs:                  portACLs,
		UntrustedVPNIfaces:        untrustedIfaces,
		RebindCP:                  rebindCP,
		Uplinks:                   uplinksPol,
		SmartEntry:                smartEntryPol,
		SafeMerge:                 node.SafeMerge,
		Containers:                containers,
		Relays:                    relays,
		State:                     state,
	}
	return ds, computeDesiredETag(ds), nil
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
	if len(out) == 0 && (role == domain.NodeRoleRelay || role == domain.NodeRoleEntry) {
		return []DesiredRelay{}, nil
	}
	return out, nil
}

func (s *Service) emit(ev *plugins.Event) {
	if s.Bus != nil {
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Now().UTC()
		}
		s.Bus.Publish(ev)
	}
}
