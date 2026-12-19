// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

// MigrationStrategy defines how existing client configs adapt when a node upgrades protocol mechanics.
type MigrationStrategy string

// Supported protocol migration strategies for existing peers.
const (
	MigrationRerender   MigrationStrategy = "rerender"
	MigrationRotateKeys MigrationStrategy = "rotate_keys"
)

// ProtocolProfileSpec declaratively describes a VPN protocol version/mechanic supported by Nezia.
type ProtocolProfileSpec struct {
	ID                string            `json:"id"`
	Label             string            `json:"label"`
	Protocol          string            `json:"protocol"`
	SchemaVersion     string            `json:"schema_version"`
	MigrationStrategy MigrationStrategy `json:"migration_strategy"`
	MinClientVersion  string            `json:"min_client_version"`
	Deprecated        bool              `json:"deprecated"`
	Notes             string            `json:"notes"`
}

// KnownProtocolProfiles returns the declarative catalog of protocol mechanics and migration paths.
func KnownProtocolProfiles() []ProtocolProfileSpec {
	return []ProtocolProfileSpec{
		{
			ID:                "3.1-mode-a",
			Label:             "AmneziaWG 3.1+ Mode A",
			Protocol:          "awg",
			SchemaVersion:     "3.1",
			MigrationStrategy: MigrationRerender,
			MinClientVersion:  "DefaultVPN 2.0+ / AmneziaWG 3.1+ / Amnis 1.2+",
			Notes:             "Canonical Mode A with HeaderProtectionKey, S1-S4, I1 QUIC, and forward-compatible ExtraParams.",
		},
		{
			ID:                "3.1-mode-b",
			Label:             "AmneziaWG 3.1 Mode B (Legacy)",
			Protocol:          "awg",
			SchemaVersion:     "3.1-b",
			MigrationStrategy: MigrationRerender,
			MinClientVersion:  "AmneziaWG 3.1+",
			Deprecated:        true,
			Notes:             "Lacks HeaderProtectionKey; upgrade to 3.1-mode-a for full Amnis router compatibility.",
		},
		{
			ID:                "2.0",
			Label:             "AmneziaWG 2.0 (Legacy)",
			Protocol:          "awg",
			SchemaVersion:     "2.0",
			MigrationStrategy: MigrationRotateKeys,
			MinClientVersion:  "AmneziaWG 2.0+",
			Deprecated:        true,
			Notes:             "Legacy obfuscation vulnerable to modern DPI; upgrade host module and reissue client configs.",
		},
		{
			ID:                "xray-reality",
			Label:             "Xray VLESS Reality",
			Protocol:          "xray",
			SchemaVersion:     "1.0",
			MigrationStrategy: MigrationRotateKeys,
			MinClientVersion:  "DefaultVPN / AmneziaVPN / Happ",
			Notes:             "Optional TCP TLS Reality fallback transport.",
		},
	}
}

// ParamsHash computes a deterministic 16-hex fingerprint of server-side AWG client parameters.
// When node protocol params or ExtraParams change, comparing Peer.ParamsHash detects stale configs.
func ParamsHash(p *AWGParams) string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(p.EndpointHost))
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(p.ListenPort))
	b.WriteByte('|')
	b.WriteString(strings.TrimSpace(p.ServerPublicKey))
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(p.MTU))
	b.WriteByte('|')
	b.WriteString(strings.TrimSpace(p.DNS1))
	b.WriteByte('|')
	b.WriteString(strings.TrimSpace(p.DNS2))
	if kvs, err := orderedAWGParams(p); err == nil {
		for _, kv := range kvs {
			b.WriteByte('|')
			b.WriteString(kv[0])
			b.WriteByte('=')
			b.WriteString(kv[1])
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

// NodeParamsHash parses raw node AWGClientParams JSON and returns its profile ID and ParamsHash.
func NodeParamsHash(raw json.RawMessage) (profile, hash string) {
	if len(raw) == 0 {
		return "", ""
	}
	var p AWGParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", ""
	}
	return classifyAWGParams(&p), ParamsHash(&p)
}

// ExtractClientPrivateKey parses the [Interface] PrivateKey from a stored client .conf strictly in RAM.
func ExtractClientPrivateKey(rawConf string) string {
	inInterface := false
	for line := range strings.SplitSeq(rawConf, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			inInterface = strings.EqualFold(t, "[Interface]")
			continue
		}
		if !inInterface {
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok && strings.EqualFold(strings.TrimSpace(k), "PrivateKey") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
