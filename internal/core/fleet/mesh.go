// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const meshPolicyKeyPrefix = "mesh_policy:"

// MeshRule allows forwarding from one VPN interface to another (optionally scoped to CIDRs).
type MeshRule struct {
	FromIface string   `json:"from_iface" yaml:"from_iface"`
	ToIface   string   `json:"to_iface" yaml:"to_iface"`
	DestCIDRs []string `json:"dest_cidrs,omitempty" yaml:"dest_cidrs,omitempty"`
}

// MeshPolicy declares native Roam P2P, Home LAN bridge, and MSS clamping rules on a node.
type MeshPolicy struct {
	MSSClamping bool       `json:"mss_clamping" yaml:"mss_clamping"`
	P2PIfaces   []string   `json:"p2p_ifaces,omitempty" yaml:"p2p_ifaces,omitempty"`
	Bridges     []MeshRule `json:"bridges,omitempty" yaml:"bridges,omitempty"`
}

// MeshPolicySettingKey returns the settings key storing a node's Roam/Mesh policy.
func MeshPolicySettingKey(nodeID string) string {
	return meshPolicyKeyPrefix + strings.TrimSpace(nodeID)
}

// GetMeshPolicy loads the persisted MeshPolicy for nodeID (nil if none configured).
func (s *Service) GetMeshPolicy(ctx context.Context, nodeID string) *MeshPolicy {
	st, err := s.Store.GetSetting(ctx, MeshPolicySettingKey(nodeID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return nil
	}
	var pol MeshPolicy
	if err := json.Unmarshal([]byte(st.Value), &pol); err != nil {
		return nil
	}
	return &pol
}

// ReadInterfaceMeta extracts manage_mode and network_role from NodeInterface.ClientParams.
func ReadInterfaceMeta(raw json.RawMessage) (manageMode, networkRole string) {
	if len(raw) == 0 {
		return "", ""
	}
	var m struct {
		ManageMode  string `json:"manage_mode"`
		NetworkRole string `json:"network_role"`
	}
	if json.Unmarshal(raw, &m) == nil {
		return strings.TrimSpace(m.ManageMode), strings.TrimSpace(m.NetworkRole)
	}
	return "", ""
}

// UpdateInterfaceMeta patches manage_mode and/or network_role inside a NodeInterface's ClientParams JSON.
func UpdateInterfaceMeta(raw json.RawMessage, manageMode, networkRole string) (json.RawMessage, error) {
	m := make(map[string]any)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	if manageMode != "" {
		switch manageMode {
		case "managed", "safe_merge", "readonly":
			m["manage_mode"] = manageMode
		default:
			return nil, fmt.Errorf("%w: invalid manage_mode %q", domain.ErrInvalidInput, manageMode)
		}
	}
	if networkRole != "" {
		switch networkRole {
		case "vpn", "home", "roam", "infra":
			m["network_role"] = networkRole
		default:
			return nil, fmt.Errorf("%w: invalid network_role %q", domain.ErrInvalidInput, networkRole)
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func defaultManageMode(name string, inst *AdoptedInstanceInput, isPrimary, nodeSafeMerge bool) string {
	lower := strings.ToLower(name)
	if strings.HasPrefix(inst.ConfigPath, "/etc/wireguard/") ||
		strings.Contains(lower, "proxy") || strings.Contains(lower, "infra") || strings.Contains(lower, "mgmt") {
		return "readonly"
	}
	if isPrimary {
		if nodeSafeMerge {
			return "safe_merge"
		}
		return "managed"
	}
	return "safe_merge"
}

func defaultNetworkRole(name string, inst *AdoptedInstanceInput) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "roam"):
		return "roam"
	case strings.Contains(lower, "home"):
		return "home"
	case strings.Contains(lower, "proxy") || strings.Contains(lower, "infra") || strings.HasPrefix(inst.ConfigPath, "/etc/wireguard/"):
		return "infra"
	default:
		for i := range inst.Peers {
			if classifyAdoptedDeviceType(domain.NodeRoleStandalone, inst.Peers[i].AllowedIPs) == domain.DeviceInfra {
				return "home"
			}
		}
		return "vpn"
	}
}

func buildInterfaceServerConfig(ni *domain.NodeInterface) json.RawMessage {
	var meta struct {
		Version         string            `json:"version"`
		Tool            string            `json:"tool"`
		ServerInterface map[string]string `json:"server_interface"`
	}
	if len(ni.ClientParams) > 0 {
		_ = json.Unmarshal(ni.ClientParams, &meta)
	}
	tool := strings.TrimSpace(meta.Tool)
	if tool == "" {
		if strings.HasPrefix(ni.ConfigPath, "/etc/wireguard/") {
			tool = "wg"
		} else {
			tool = "awg"
		}
	}
	container := strings.TrimSpace(ni.ContainerName)
	if container == "" {
		container = "host"
	}
	raw, _ := json.Marshal(map[string]any{
		"version":     meta.Version,
		"tool":        tool,
		"container":   container,
		"config_path": ni.ConfigPath,
		"listen_port": ni.ListenPort,
		"interface":   meta.ServerInterface,
	})
	return raw
}

// buildAWGContainers emits DesiredContainers for every managed or safe_merge AWG interface
// on a node, completely skipping interfaces marked "readonly".
func (s *Service) buildAWGContainers(ctx context.Context, node *domain.Node, peers []domain.Peer) []DesiredContainer {
	ifaces, _ := s.Store.ListNodeInterfaces(ctx, node.ID)
	primaryName := primaryAWGInterfaceName(node.AWGServerConfig)

	awgIfaces := make([]domain.NodeInterface, 0, len(ifaces))
	for i := range ifaces {
		if ifaces[i].Protocol == domain.ProtocolAWG {
			awgIfaces = append(awgIfaces, ifaces[i])
		}
	}

	if len(awgIfaces) == 0 {
		if len(node.AWGServerConfig) == 0 {
			return nil
		}
		return []DesiredContainer{{
			Name:         containerNameFromConfig(node.AWGServerConfig, "awg"),
			Protocol:     "awg",
			Engine:       string(node.Engine),
			SafeMerge:    node.SafeMerge,
			ServerConfig: node.AWGServerConfig,
			Peers:        collectPeersForInterface(peers, primaryName, true),
		}}
	}

	out := make([]DesiredContainer, 0, len(awgIfaces))
	for i := range awgIfaces {
		ni := &awgIfaces[i]
		mode, _ := ReadInterfaceMeta(ni.ClientParams)
		if mode == "readonly" {
			continue
		}
		srvCfg := buildInterfaceServerConfig(ni)
		if ni.IsPrimary && len(node.AWGServerConfig) > 0 {
			srvCfg = node.AWGServerConfig
		}
		cname := ni.Name
		if ni.ContainerName != "" && ni.ContainerName != "host" {
			cname = ni.ContainerName
		}
		out = append(out, DesiredContainer{
			Name:         cname,
			Protocol:     "awg",
			Engine:       string(ni.Engine),
			SafeMerge:    node.SafeMerge || mode == "safe_merge",
			ServerConfig: srvCfg,
			Peers:        collectPeersForInterface(peers, ni.Name, ni.IsPrimary),
		})
	}
	return out
}

func collectPeersForInterface(peers []domain.Peer, ifaceName string, includeDefault bool) []DesiredPeer {
	out := make([]DesiredPeer, 0)
	for i := range peers {
		p := &peers[i]
		if p.Protocol != domain.ProtocolAWG {
			continue
		}
		if p.Status != domain.PeerStatusActive && p.Status != domain.PeerStatusProvisioning {
			continue
		}
		if p.InterfaceName != ifaceName && !(includeDefault && p.InterfaceName == "") {
			continue
		}
		allowed := p.AllowedIPs
		if strings.TrimSpace(p.RoutedCIDRs) != "" && allowed != "" {
			allowed = allowed + ", " + strings.TrimSpace(p.RoutedCIDRs)
		}
		out = append(out, DesiredPeer{
			PublicKey:    p.PublicKey,
			AllowedIPs:   allowed,
			PresharedKey: p.PresharedKey,
		})
	}
	return out
}
