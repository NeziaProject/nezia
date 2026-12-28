// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// parseUplinkAWGParams parses node_interfaces.client_params JSON where numeric/range fields
// may be JSON strings ("7", "0-63", "107-126") or numbers, using canonical AWG 3.1+ INI keys (P0-4).
func parseUplinkAWGParams(raw json.RawMessage) (params map[string]string, mtu int, err error) {
	params = make(map[string]string)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return params, 0, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var m map[string]any
	if decErr := dec.Decode(&m); decErr != nil {
		return nil, 0, decErr
	}
	canonicalByNorm := make(map[string]string, 26)
	for _, k := range vpn.OrderedServerAWGParamKeys() {
		canonicalByNorm[normalizeParamKey(k)] = k
	}
	for k, val := range m {
		s := stringifyJSONValue(val)
		if s == "" {
			continue
		}
		norm := normalizeParamKey(k)
		if norm == "mtu" {
			if n, convErr := strconv.Atoi(s); convErr == nil && n > 0 {
				mtu = n
			}
			continue
		}
		if canon, ok := canonicalByNorm[norm]; ok {
			params[canon] = s
		}
	}
	return params, mtu, nil
}

func normalizeParamKey(k string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", ""))
}

func stringifyJSONValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case bool:
		if x {
			return "on"
		}
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func hasUnsafeLineBreak(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func isValidWGKey(s string) bool {
	if s == "" || hasUnsafeLineBreak(s) {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(raw) == 32
}
