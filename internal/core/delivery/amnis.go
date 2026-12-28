// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package delivery

import (
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// SchemaVersionV2 identifies the Amnis-compatible /sub/<token> JSON v2 contract (ADR-0011).
const SchemaVersionV2 = "2.0"

// AmnisCommands holds ready-to-paste CLI commands for Amnis routers (Keenetic / OpenWrt).
type AmnisCommands struct {
	SetProfile  string   `json:"set_profile,omitempty"`
	AddSub      string   `json:"add_sub,omitempty"`
	RelaySet    string   `json:"relay_set,omitempty"`
	FailoverSet string   `json:"failover_set,omitempty"`
	S2SRoutes   []string `json:"s2s_routes,omitempty"`
}

// AmnisMetadata exposes router-optimized MTU, failover endpoints, AMNIS_S2S CIDRs, and CLI commands.
type AmnisMetadata struct {
	MTU               int           `json:"mtu"`
	KeepaliveSec      int           `json:"keepalive_sec"`
	RoutedCIDRs       []string      `json:"routed_cidrs,omitempty"`
	FailoverEndpoints []string      `json:"failover_endpoints,omitempty"`
	Commands          AmnisCommands `json:"commands"`
}

// AttachSubURL populates subscription-dependent CLI commands once the public /sub URL is known.
func (p *Payload) AttachSubURL(subURL string) {
	if p == nil || p.Amnis == nil {
		return
	}
	u := strings.TrimSpace(subURL)
	if u == "" {
		return
	}
	p.Amnis.Commands.AddSub = fmt.Sprintf("amnis vpn add '%s'", escapeSingleQuotes(u))
}

func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}

func buildAmnisMetadata(peer *domain.Peer, routes []RouteOption, vpnURI, selectedRouteID string) *AmnisMetadata {
	mtu := vpn.ExtractConfMTU(peer.RawConf)
	if mtu == 0 {
		mtu = vpn.DefaultClientMTU
		if peer.DeviceType == domain.DeviceRouter {
			mtu = vpn.RouterDefaultMTU
		}
	}

	cidrs := splitCSV(peer.RoutedCIDRs)
	failover := make([]string, 0, len(routes))
	var primaryRelay, directEndpoint string
	for _, rt := range routes {
		if rt.Endpoint == "" {
			continue
		}
		if rt.IsDirect {
			directEndpoint = rt.Endpoint
			continue
		}
		if selectedRouteID != "direct" && primaryRelay == "" && (rt.ID == selectedRouteID || (selectedRouteID == "" && rt.IsDefault)) {
			primaryRelay = rt.Endpoint
		}
		failover = append(failover, rt.Endpoint)
	}
	if selectedRouteID != "direct" && primaryRelay == "" && len(failover) > 0 {
		primaryRelay = failover[0]
	}
	if directEndpoint != "" {
		failover = append(failover, directEndpoint)
	}

	cmds := AmnisCommands{}
	if vpnURI != "" {
		safeURI := escapeSingleQuotes(vpnURI)
		if primaryRelay != "" {
			cmds.SetProfile = fmt.Sprintf("amnis vpn set '%s' --relay %s", safeURI, primaryRelay)
		} else {
			cmds.SetProfile = fmt.Sprintf("amnis vpn set '%s'", safeURI)
		}
	}
	if primaryRelay != "" {
		cmds.RelaySet = "amnis vpn relay set " + primaryRelay
		cmds.FailoverSet = "amnis vpn failover set --mode relay_fallback --auto-failback"
	}
	if len(cidrs) > 0 {
		cmds.S2SRoutes = make([]string, 0, len(cidrs))
		for _, c := range cidrs {
			cmds.S2SRoutes = append(cmds.S2SRoutes, fmt.Sprintf(`amnis route add %s --comment "nezia-s2s"`, c))
		}
	}

	return &AmnisMetadata{
		MTU:               mtu,
		KeepaliveSec:      vpn.RouterKeepaliveSec,
		RoutedCIDRs:       cidrs,
		FailoverEndpoints: failover,
		Commands:          cmds,
	}
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
