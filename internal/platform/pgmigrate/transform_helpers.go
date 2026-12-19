// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"bytes"
	"encoding/json"
	"net"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// Fixed namespace UUID for deterministic v1 int-PK -> v2 UUIDv5 mapping.
var nezV1Namespace = uuid.MustParse("6e657a69-6132-5000-8000-000000000001")

func deterministicUUID(kind, key string) string {
	return uuid.NewSHA1(nezV1Namespace, []byte(kind+":"+key)).String()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func cleanJSON(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return trimmed
}

func resolveUserID(userUUID *string, tgID int64, byTG map[int64]string, known map[string]bool) string {
	if u := strings.TrimSpace(deref(userUUID)); u != "" && known[u] {
		return u
	}
	return byTG[tgID]
}

func resolvePeerNode(v1NodeID *int64, byV1ID, ifaceByV1ID map[int64]string, fallbackID string) (nodeID, iface string) {
	if v1NodeID != nil {
		if id, ok := byV1ID[*v1NodeID]; ok {
			ifName := ifaceByV1ID[*v1NodeID]
			if ifName == "" {
				ifName = "awg0"
			}
			return id, ifName
		}
	}
	return fallbackID, "awg0"
}

func mapNodeRole(raw, name string) (role domain.NodeRole, warning string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "entry":
		return domain.NodeRoleEntry, ""
	case "exit":
		return domain.NodeRoleExit, ""
	case "relay":
		return domain.NodeRoleRelay, ""
	case "standalone", "":
		return domain.NodeRoleStandalone, ""
	default:
		return domain.NodeRoleStandalone, "node " + name + " role " + raw + " mapped to standalone"
	}
}

func mapNodeStatus(status, health string) domain.NodeStatus {
	st := strings.ToLower(strings.TrimSpace(status))
	hl := strings.ToLower(strings.TrimSpace(health))
	if st == "draining" {
		return domain.NodeStatusDraining
	}
	if st == "offline" || hl == "offline" || hl == "error" {
		return domain.NodeStatusOffline
	}
	return domain.NodeStatusActive
}

func mapPeerStatus(raw string) domain.PeerStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "provisioning":
		return domain.PeerStatusProvisioning
	case "disabled":
		return domain.PeerStatusDisabled
	case "expired":
		return domain.PeerStatusExpired
	default:
		return domain.PeerStatusActive
	}
}

func normalizeAWGClientParams(raw json.RawMessage, endpoint string) json.RawMessage {
	cleaned := cleanJSON(raw)
	if len(cleaned) == 0 {
		return nil
	}
	var in map[string]any
	if err := json.Unmarshal(cleaned, &in); err != nil {
		return cleaned
	}
	canonical := map[string]string{
		"host":                   "endpoint_host",
		"endpoint_host":          "endpoint_host",
		"port":                   "listen_port",
		"listen_port":            "listen_port",
		"public_key":             "server_public_key",
		"server_public_key":      "server_public_key",
		"subnet_prefix":          "subnet_prefix",
		"mtu":                    "mtu",
		"dns1":                   "dns1",
		"dns2":                   "dns2",
		"headerprotectionkey":    "HeaderProtectionKey",
		"contentpaddingaddition": "ContentPaddingAddition",
		"randomtrailers":         "RandomTrailers",
		"disablecookies":         "DisableCookies",
		"jc":                     "Jc", "jmin": "Jmin", "jmax": "Jmax",
		"s1": "S1", "s2": "S2", "s3": "S3", "s4": "S4",
		"h1": "H1", "h2": "H2", "h3": "H3", "h4": "H4",
		"i1": "I1", "i2": "I2", "i3": "I3", "i4": "I4", "i5": "I5",
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if target, ok := canonical[strings.ToLower(k)]; ok {
			out[target] = normalizeParamValue(target, v)
		} else {
			out[k] = v
		}
	}
	if _, ok := out["endpoint_host"]; !ok && endpoint != "" {
		if h, p, err := net.SplitHostPort(strings.TrimSpace(endpoint)); err == nil {
			out["endpoint_host"] = h
			if _, hasPort := out["listen_port"]; !hasPort {
				if pn, convErr := strconv.Atoi(p); convErr == nil && pn > 0 {
					out["listen_port"] = pn
				}
			}
		} else {
			out["endpoint_host"] = strings.TrimSpace(endpoint)
		}
	}
	marshaled, err := json.Marshal(out)
	if err != nil {
		return cleaned
	}
	return marshaled
}

func normalizeParamValue(key string, val any) any {
	if key == "listen_port" || key == "mtu" {
		if s, ok := val.(string); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				return n
			}
		}
		return val
	}
	switch v := val.(type) {
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case bool:
		if v {
			return "1"
		}
		return "0"
	default:
		return val
	}
}

func extractRawConfFromURI(rawURI string) string {
	if !strings.HasPrefix(rawURI, "vpn://") {
		return ""
	}
	env, err := vpn.DecodeAmneziaVPNURI(rawURI)
	if err != nil {
		return ""
	}
	containers, ok := env["containers"].([]any)
	if !ok || len(containers) == 0 {
		return ""
	}
	first, ok := containers[0].(map[string]any)
	if !ok {
		return ""
	}
	awgMap, ok := first["awg"].(map[string]any)
	if !ok {
		return ""
	}
	rawLast, ok := awgMap["last_config"].(string)
	if !ok || strings.TrimSpace(rawLast) == "" {
		return ""
	}
	var last struct {
		Config string `json:"config"`
	}
	if err := json.Unmarshal([]byte(rawLast), &last); err != nil {
		return ""
	}
	return strings.TrimSpace(last.Config)
}
