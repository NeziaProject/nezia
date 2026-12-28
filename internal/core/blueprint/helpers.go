// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package blueprint

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (e *Engine) loadNodeMap(ctx context.Context) map[string]*domain.Node {
	nodes, err := e.Store.ListNodes(ctx)
	if err != nil {
		return map[string]*domain.Node{}
	}
	out := make(map[string]*domain.Node, len(nodes))
	for i := range nodes {
		out[strings.ToLower(nodes[i].Name)] = &nodes[i]
	}
	return out
}

func defaultRole(r string) string {
	if s := strings.TrimSpace(r); s != "" {
		return s
	}
	return "backup-exit"
}

func ifaceNetworkRole(raw json.RawMessage) string {
	var m map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if v, ok := m["network_role"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func setIfaceNetworkRole(raw json.RawMessage, role string) json.RawMessage {
	m := make(map[string]any)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	m["network_role"] = strings.TrimSpace(role)
	b, _ := json.Marshal(m)
	return b
}

func meshMatches(cur *fleet.MeshPolicy, want *MeshBlueprint) bool {
	if cur == nil || want == nil {
		return false
	}
	if cur.MSSClamping != want.MSSClamping || !slices.Equal(cur.P2PIfaces, want.P2PIfaces) || len(cur.Bridges) != len(want.Bridges) {
		return false
	}
	for i := range want.Bridges {
		if cur.Bridges[i].FromIface != want.Bridges[i].FromIface ||
			cur.Bridges[i].ToIface != want.Bridges[i].ToIface ||
			!slices.Equal(cur.Bridges[i].DestCIDRs, want.Bridges[i].DestCIDRs) {
			return false
		}
	}
	return true
}

func smartEntryMatches(cur *fleet.SmartEntryPolicy, want *SmartEntryBlueprint) bool {
	if cur == nil || want == nil {
		return false
	}
	if cur.Enabled != want.Enabled || cur.BlockDoT != want.BlockDoT || cur.BlockVPNAAAA != want.BlockVPNAAAA {
		return false
	}
	if len(want.ClientIfaces) > 0 && !slices.Equal(cur.ClientIfaces, want.ClientIfaces) {
		return false
	}
	if len(want.Lists) > 0 && !slices.Equal(cur.EnabledLists, want.Lists) {
		return false
	}
	return true
}
