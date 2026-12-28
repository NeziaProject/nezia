// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

var reExtraParamKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)

var reservedWGKeys = map[string]bool{
	"privatekey": true, "publickey": true, "presharedkey": true,
	"address": true, "dns": true, "mtu": true, "allowedips": true,
	"endpoint": true, "listenport": true, "persistentkeepalive": true,
	"preup": true, "postup": true, "predown": true, "postdown": true,
	"table": true, "saveconfig": true, "fwmark": true,
}

// ProtocolStandard describes the target VPN protocol baseline and minimum dataplane versions.
type ProtocolStandard struct {
	TargetProfile       string   `json:"target_profile"`
	TargetLabel         string   `json:"target_label"`
	MinAWGKmodVersion   string   `json:"min_awg_kmod_version"`
	RecommendedAWGGoTag string   `json:"recommended_awg_go_tag"`
	RecommendedModes    []string `json:"recommended_modes"`
	DeprecatedModes     []string `json:"deprecated_modes"`
}

// DefaultProtocolStandard returns the current Nezia 2.0 AmneziaWG 3.1+ Mode A baseline.
func DefaultProtocolStandard() ProtocolStandard {
	return ProtocolStandard{
		TargetProfile:       "3.1-mode-a",
		TargetLabel:         "AmneziaWG 3.1+ Mode A",
		MinAWGKmodVersion:   "3.1.0",
		RecommendedAWGGoTag: "v3.1.20261116",
		RecommendedModes:    []string{"3.1-mode-a"},
		DeprecatedModes:     []string{"1.0", "1.5", "2.0", "3.1-mode-b"},
	}
}

// NodeProtocolEvaluation summarizes one node's dataplane protocol readiness and upgrade path.
type NodeProtocolEvaluation struct {
	Mode        string   `json:"protocol_mode"`
	KmodVersion string   `json:"kmod_version,omitempty"`
	Status      string   `json:"protocol_status"` // current | upgrade_recommended | legacy | unknown
	Advice      []string `json:"protocol_advice,omitempty"`
	UpgradeHint string   `json:"protocol_upgrade_hint,omitempty"`
}

// SanitizeExtraParams validates forward-compatible obfuscation parameters for AWG 3.2+/4.0 evolution.
func SanitizeExtraParams(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	for k, v := range in {
		key := strings.TrimSpace(k)
		if !reExtraParamKey.MatchString(key) || reservedWGKeys[strings.ToLower(key)] {
			return nil, fmt.Errorf("%w: invalid or reserved protocol parameter %q", domain.ErrInvalidInput, k)
		}
		val := strings.TrimSpace(v)
		if val == "" {
			continue
		}
		clean, err := SanitizeWGValue(key, val)
		if err != nil {
			return nil, err
		}
		out[key] = clean
	}
	return out, nil
}

func validateClientConfFields(clientPriv, clientIP, dns1, dns2, serverPub, endpointHost, allowedIPs string) error {
	for _, kv := range [][2]string{
		{"PrivateKey", clientPriv},
		{"Address", clientIP},
		{"DNS", dns1},
		{"DNS", dns2},
		{"PublicKey", serverPub},
		{"Endpoint", endpointHost},
		{"AllowedIPs", allowedIPs},
	} {
		if _, err := SanitizeWGValue(kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func orderedAWGParams(p *AWGParams) ([][2]string, error) {
	base := [][2]string{
		{"HeaderProtectionKey", p.HeaderProtectionKey},
		{"ContentPaddingAddition", p.ContentPaddingAddition},
		{"RekeyAfterTime", p.RekeyAfterTime},
		{"RekeyTimeout", p.RekeyTimeout},
		{"RejectAfterTime", p.RejectAfterTime},
		{"KeepaliveTimeout", p.KeepaliveTimeout},
		{"MaxHandshakeAttempts", p.MaxHandshakeAttempts},
		{"RandomTrailers", p.RandomTrailers},
		{"DisableCookies", p.DisableCookies},
		{"Jc", p.Jc},
		{"Jmin", p.Jmin},
		{"Jmax", p.Jmax},
		{"S1", p.S1},
		{"S2", p.S2},
		{"S3", p.S3},
		{"S4", p.S4},
		{"H1", p.H1},
		{"H2", p.H2},
		{"H3", p.H3},
		{"H4", p.H4},
		{"I1", p.I1},
		{"I2", p.I2},
		{"I3", p.I3},
		{"I4", p.I4},
		{"I5", p.I5},
	}
	out := make([][2]string, 0, len(base)+len(p.ExtraParams))
	for _, kv := range base {
		if kv[1] == "" {
			continue
		}
		clean, err := SanitizeWGValue(kv[0], kv[1])
		if err != nil {
			return nil, err
		}
		out = append(out, [2]string{kv[0], clean})
	}
	if len(p.ExtraParams) > 0 {
		extra, err := SanitizeExtraParams(p.ExtraParams)
		if err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, [2]string{k, extra[k]})
		}
	}
	return out, nil
}

// EvaluateNodeProtocol inspects a node's stored AWG params and latest audit to assess protocol readiness.
func EvaluateNodeProtocol(node *domain.Node, std *ProtocolStandard) NodeProtocolEvaluation {
	if node == nil {
		return NodeProtocolEvaluation{Mode: "unknown", Status: "unknown"}
	}
	if std == nil {
		def := DefaultProtocolStandard()
		std = &def
	}
	ev := NodeProtocolEvaluation{Mode: "unknown", Status: "unknown"}

	var params AWGParams
	if len(node.AWGClientParams) > 0 && json.Unmarshal(node.AWGClientParams, &params) == nil {
		ev.Mode = classifyAWGParams(&params)
	}

	var auditDoc struct {
		System struct {
			AWGKmodLoaded  bool   `json:"awg_kmod_loaded"`
			AWGKmodVersion string `json:"awg_kmod_version"`
		} `json:"system"`
	}
	if len(node.LastAudit) > 0 && json.Unmarshal(node.LastAudit, &auditDoc) == nil {
		ev.KmodVersion = strings.TrimSpace(auditDoc.System.AWGKmodVersion)
	}

	if node.Role == domain.NodeRoleRelay {
		ev.Mode = "l4-nftables"
		ev.Status = "current"
		return ev
	}

	switch ev.Mode {
	case "3.1-mode-a":
		ev.Status = "current"
	case "3.1-mode-b":
		ev.Status = "upgrade_recommended"
		ev.Advice = append(ev.Advice, "Upgrade to AWG 3.1+ Mode A (HeaderProtectionKey) for full Amnis router compatibility")
	case "1.0", "1.5", "2.0":
		ev.Status = "legacy"
		ev.Advice = append(ev.Advice, fmt.Sprintf("UNSAFE legacy AWG %s (< 3.1): detectable by DPI and puts your server IP and VDS at risk of blocking — upgrade to %s and disable legacy", ev.Mode, std.TargetLabel))
	default:
		if ev.KmodVersion != "" {
			ev.Status = "current"
		}
	}

	if ev.KmodVersion != "" && std.MinAWGKmodVersion != "" && CompareSemVer(ev.KmodVersion, std.MinAWGKmodVersion) < 0 {
		if ev.Status == "current" {
			ev.Status = "upgrade_recommended"
		}
		ev.Advice = append(ev.Advice, fmt.Sprintf("amneziawg kernel module %s < recommended %s", ev.KmodVersion, std.MinAWGKmodVersion))
	}

	if ev.Status == "upgrade_recommended" || ev.Status == "legacy" {
		ev.UpgradeHint = protocolUpgradeHint(node.Engine)
	}
	return ev
}

func classifyAWGParams(p *AWGParams) string {
	if strings.TrimSpace(p.HeaderProtectionKey) != "" {
		return "3.1-mode-a"
	}
	if p.ContentPaddingAddition != "" || p.RekeyAfterTime != "" || p.RandomTrailers != "" || p.DisableCookies != "" {
		return "3.1-mode-b"
	}
	if p.S3 != "" || p.S4 != "" {
		return "2.0"
	}
	if p.I1 != "" {
		return "1.5"
	}
	if p.ServerPublicKey != "" {
		return "1.0"
	}
	return "unknown"
}

func protocolUpgradeHint(eng domain.DataplaneEngine) string {
	switch eng {
	case domain.EngineDocker:
		return "Pull updated amneziawg/nezia-awg image or migrate Nezia Lite to native kernel standalone"
	case domain.EngineUserspace:
		return "Update /usr/local/bin/amneziawg-go to latest 3.1+ release and restart interface"
	default:
		return "Update amneziawg-dkms package (apt update && apt upgrade amneziawg-dkms) and reload module"
	}
}
