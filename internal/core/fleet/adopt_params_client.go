// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

var knownAWGFieldNames = map[string]bool{
	"HeaderProtectionKey":    true,
	"ContentPaddingAddition": true,
	"RekeyAfterTime":         true,
	"RekeyTimeout":           true,
	"RejectAfterTime":        true,
	"KeepaliveTimeout":       true,
	"MaxHandshakeAttempts":   true,
	"RandomTrailers":         true,
	"DisableCookies":         true,
	"Jc":                     true,
	"Jmin":                   true,
	"Jmax":                   true,
	"S1":                     true,
	"S2":                     true,
	"S3":                     true,
	"S4":                     true,
	"H1":                     true,
	"H2":                     true,
	"H3":                     true,
	"H4":                     true,
	"I1":                     true,
	"I2":                     true,
	"I3":                     true,
	"I4":                     true,
	"I5":                     true,
}

var serverOnlyWGKeys = map[string]bool{
	"privatekey": true, "address": true, "listenport": true,
	"postup": true, "postdown": true, "preup": true, "predown": true,
	"fwmark": true, "table": true, "saveconfig": true,
	"publickey": true, "presharedkey": true, "allowedips": true,
	"endpoint": true, "persistentkeepalive": true,
}

func buildClientParams(host string, inst *AdoptedInstanceInput) map[string]any {
	out := map[string]any{
		"endpoint_host":     host,
		"listen_port":       inst.ListenPort,
		"server_public_key": inst.ServerPubKey,
		"subnet_prefix":     inst.SubnetPrefix,
	}
	extra := make(map[string]string)
	for k, v := range inst.Interface {
		clean, err := vpn.SanitizeWGValue(k, v)
		if err != nil {
			continue
		}
		if knownAWGFieldNames[k] {
			out[k] = clean
			continue
		}
		switch strings.ToLower(k) {
		case "mtu":
			if n, convErr := strconv.Atoi(clean); convErr == nil && n >= 1200 && n <= 1500 {
				out["mtu"] = n
			}
			continue
		case "dns":
			parts := strings.Split(clean, ",")
			if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
				out["dns1"] = strings.TrimSpace(parts[0])
			}
			if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
				out["dns2"] = strings.TrimSpace(parts[1])
			}
			continue
		}
		if serverOnlyWGKeys[strings.ToLower(k)] {
			continue
		}
		extra[k] = clean
	}
	if len(extra) > 0 {
		sanitized := make(map[string]string, len(extra))
		for k, v := range extra {
			if one, err := vpn.SanitizeExtraParams(map[string]string{k: v}); err == nil {
				maps.Copy(sanitized, one)
			}
		}
		if len(sanitized) > 0 {
			out["extra_params"] = sanitized
		}
	}
	return out
}

func preserveClientOverrides(dst map[string]any, prevRaw json.RawMessage) {
	if len(prevRaw) == 0 {
		return
	}
	var prev vpn.AWGParams
	if json.Unmarshal(prevRaw, &prev) != nil {
		return
	}
	if _, hasMTU := dst["mtu"]; !hasMTU && prev.MTU > 0 {
		dst["mtu"] = prev.MTU
	}
	if _, hasDNS1 := dst["dns1"]; !hasDNS1 && prev.DNS1 != "" {
		dst["dns1"] = prev.DNS1
	}
	if _, hasDNS2 := dst["dns2"]; !hasDNS2 && prev.DNS2 != "" {
		dst["dns2"] = prev.DNS2
	}
	if len(prev.ExtraParams) > 0 {
		merged := make(map[string]string, len(prev.ExtraParams))
		maps.Copy(merged, prev.ExtraParams)
		if cur, ok := dst["extra_params"].(map[string]string); ok {
			maps.Copy(merged, cur)
		}
		dst["extra_params"] = merged
	}
}
