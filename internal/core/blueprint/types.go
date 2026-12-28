// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package blueprint implements Nezia v1.12 declarative scenario blueprints
// (`plan` diff preview and idempotent `apply`) shared by WebUI wizards, CLI, and MCP.
package blueprint

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

// Blueprint describes desired multi-node VPN topology state (YAML or JSON).
type Blueprint struct {
	Version  int             `yaml:"version" json:"version"`
	Scenario string          `yaml:"scenario,omitempty" json:"scenario,omitempty"`
	Nodes    []NodeBlueprint `yaml:"nodes,omitempty" json:"nodes,omitempty"`
	Links    []LinkBlueprint `yaml:"links,omitempty" json:"links,omitempty"`
}

// NodeBlueprint declares desired role, hardening, interfaces, mesh, and Smart Entry for one node.
type NodeBlueprint struct {
	Name       string               `yaml:"name" json:"name"`
	Role       string               `yaml:"role,omitempty" json:"role,omitempty"`
	Harden     bool                 `yaml:"harden,omitempty" json:"harden,omitempty"`
	Interfaces []InterfaceBlueprint `yaml:"interfaces,omitempty" json:"interfaces,omitempty"`
	Mesh       *MeshBlueprint       `yaml:"mesh,omitempty" json:"mesh,omitempty"`
	SmartEntry *SmartEntryBlueprint `yaml:"smart_entry,omitempty" json:"smart_entry,omitempty"`
}

// InterfaceBlueprint declares one AWG interface's role and Stealth ACL.
type InterfaceBlueprint struct {
	Name        string   `yaml:"name" json:"name"`
	Port        int      `yaml:"port,omitempty" json:"port,omitempty"`
	Preset      string   `yaml:"preset,omitempty" json:"preset,omitempty"`
	NetworkRole string   `yaml:"network_role,omitempty" json:"network_role,omitempty"`
	StealthACL  []string `yaml:"stealth_acl,omitempty" json:"stealth_acl,omitempty"`
}

// MeshBlueprint declares P2P, cross-network bridges, and TCP MSS clamping.
type MeshBlueprint struct {
	MSSClamping bool             `yaml:"mss_clamping" json:"mss_clamping"`
	P2PIfaces   []string         `yaml:"p2p_ifaces,omitempty" json:"p2p_ifaces,omitempty"`
	Bridges     []fleet.MeshRule `yaml:"bridges,omitempty" json:"bridges,omitempty"`
}

// SmartEntryBlueprint declares Mode B Smart Entry ULM settings.
type SmartEntryBlueprint struct {
	Enabled      bool     `yaml:"enabled" json:"enabled"`
	ClientIfaces []string `yaml:"client_ifaces,omitempty" json:"client_ifaces,omitempty"`
	Lists        []string `yaml:"lists,omitempty" json:"lists,omitempty"`
	BlockDoT     bool     `yaml:"block_dot" json:"block_dot"`
	BlockVPNAAAA bool     `yaml:"block_vpn_aaaa" json:"block_vpn_aaaa"`
}

// LinkBlueprint declares an inter-node backbone link.
type LinkBlueprint struct {
	From             string `yaml:"from" json:"from"`
	To               string `yaml:"to" json:"to"`
	Role             string `yaml:"role,omitempty" json:"role,omitempty"`
	Preset           string `yaml:"preset,omitempty" json:"preset,omitempty"`
	Priority         int    `yaml:"priority,omitempty" json:"priority,omitempty"`
	AutoStealthACL   *bool  `yaml:"auto_stealth_acl,omitempty" json:"auto_stealth_acl,omitempty"`
	CreateInfraIface bool   `yaml:"create_infra_iface,omitempty" json:"create_infra_iface,omitempty"`
}

// PlanStep describes one planned change (create | update | noop | warn).
type PlanStep struct {
	Action string `json:"action"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// PlanSummary aggregates planned actions by type.
type PlanSummary struct {
	Create int `json:"create"`
	Update int `json:"update"`
	Noop   int `json:"noop"`
	Warn   int `json:"warn"`
}

// PlanResult is returned by Engine.Plan without mutating persistent state.
type PlanResult struct {
	Scenario string      `json:"scenario,omitempty"`
	Summary  PlanSummary `json:"summary"`
	Steps    []PlanStep  `json:"steps"`
}

// ApplyStepResult reports the execution result of one applied step.
type ApplyStepResult struct {
	Target string `json:"target"`
	Kind   string `json:"kind"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ApplyResult summarizes an idempotent Engine.Apply run.
type ApplyResult struct {
	Plan    *PlanResult       `json:"plan"`
	Applied int               `json:"applied"`
	Failed  int               `json:"failed"`
	Results []ApplyStepResult `json:"results"`
}

// PresetMeta describes a built-in scenario wizard template.
type PresetMeta struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	NameRU        string `json:"name_ru"`
	Description   string `json:"description"`
	DescriptionRU string `json:"description_ru"`
}

// BuiltinPresets returns the 3 canonical v1.12 declarative scenario templates.
func BuiltinPresets() []PresetMeta {
	return []PresetMeta{
		{
			ID:            "home-gateway",
			Name:          "Home Gateway (AWG 3.1+ QUIC :443 + Stealth ACL)",
			NameRU:        "Домашний шлюз (AWG 3.1+ QUIC :443 + Stealth ACL)",
			Description:   "Hardens a standalone gateway node with D-47, network_role=home on awg0, and optional static-IP Stealth ACL.",
			DescriptionRU: "Настраивает шлюз с D-47, ролью home на awg0 и опциональным Stealth ACL по вашему IP.",
		},
		{
			ID:            "roam-lan-mesh",
			Name:          "Roam & Home LAN Mesh (awg-roam -> awg0 + MSS Clamping)",
			NameRU:        "Roam-доступ в домашнюю LAN (awg-roam -> awg0 + MSS)",
			Description:   "Configures table inet nezia_mesh bridging roaming devices into your home router LAN CIDR with TCP MSS clamping.",
			DescriptionRU: "Настраивает мост table inet nezia_mesh с мобильных устройств в домашнюю LAN за роутером и включает TCP MSS Clamping.",
		},
		{
			ID:            "ru-entry-smart",
			Name:          "Smart Entry + Multi-Exit (Native Go DNS + Amnis ULM)",
			NameRU:        "Smart Entry + Multi-Exit (Go DNS + списки Amnis ULM)",
			Description:   "Configures an Entry node with Mode B Smart Entry (default Amnis lists, DoT & AAAA guards) and links it to an Exit node.",
			DescriptionRU: "Включает на входной ноде Smart Entry Mode B (базовые списки Amnis, защита DoT/AAAA) и связывает с Exit-нодой.",
		},
	}
}

// Parse decodes YAML or JSON text into a validated Blueprint.
func Parse(raw []byte) (*Blueprint, error) {
	var bp Blueprint
	if err := yaml.Unmarshal(raw, &bp); err != nil {
		return nil, fmt.Errorf("%w: parse blueprint yaml: %w", domain.ErrInvalidInput, err)
	}
	if bp.Version == 0 {
		bp.Version = 1
	}
	if bp.Version != 1 {
		return nil, fmt.Errorf("%w: unsupported blueprint version %d (want 1)", domain.ErrInvalidInput, bp.Version)
	}
	if len(bp.Nodes) == 0 && len(bp.Links) == 0 {
		return nil, fmt.Errorf("%w: blueprint must declare at least one node or link", domain.ErrInvalidInput)
	}
	return &bp, nil
}

// BuildPreset synthesizes a ready-to-plan Blueprint for one of the 3 built-in scenarios.
func BuildPreset(presetID, nodeName, exitNode, lanCIDR, homeIP string) (*Blueprint, error) {
	node := strings.TrimSpace(nodeName)
	if node == "" {
		return nil, fmt.Errorf("%w: node name is required for scenario preset", domain.ErrInvalidInput)
	}
	switch strings.ToLower(strings.TrimSpace(presetID)) {
	case "home-gateway":
		var acl []string
		if ip := strings.TrimSpace(homeIP); ip != "" {
			acl = []string{ip}
		}
		return &Blueprint{
			Version:  1,
			Scenario: "home-gateway",
			Nodes: []NodeBlueprint{{
				Name:   node,
				Role:   "standalone",
				Harden: true,
				Interfaces: []InterfaceBlueprint{{
					Name:        "awg0",
					Port:        443,
					Preset:      "quic",
					NetworkRole: "home",
					StealthACL:  acl,
				}},
			}},
		}, nil
	case "roam-lan-mesh":
		var dest []string
		if c := strings.TrimSpace(lanCIDR); c != "" {
			dest = []string{c}
		}
		return &Blueprint{
			Version:  1,
			Scenario: "roam-lan-mesh",
			Nodes: []NodeBlueprint{{
				Name: node,
				Mesh: &MeshBlueprint{
					MSSClamping: true,
					P2PIfaces:   []string{"awg-roam"},
					Bridges: []fleet.MeshRule{{
						FromIface: "awg-roam",
						ToIface:   "awg0",
						DestCIDRs: dest,
					}},
				},
			}},
		}, nil
	case "ru-entry-smart":
		bp := &Blueprint{
			Version:  1,
			Scenario: "ru-entry-smart",
			Nodes: []NodeBlueprint{{
				Name:   node,
				Role:   "entry",
				Harden: true,
				SmartEntry: &SmartEntryBlueprint{
					Enabled:      true,
					ClientIfaces: []string{"awg-clients"},
					BlockDoT:     true,
					BlockVPNAAAA: true,
				},
			}},
		}
		if ex := strings.TrimSpace(exitNode); ex != "" {
			bp.Links = []LinkBlueprint{{
				From:   node,
				To:     ex,
				Role:   "primary-exit",
				Preset: "dtls",
			}}
		}
		return bp, nil
	default:
		return nil, fmt.Errorf("%w: unknown scenario preset %q", domain.ErrInvalidInput, presetID)
	}
}
