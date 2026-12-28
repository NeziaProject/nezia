// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package awg

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// syncPeerRoutes idempotently reconciles Linux kernel routes for peer AllowedIPs outside
// the interface's own connected subnet (e.g. Site-to-Site routed_cidrs such as 10.42.0.0/24).
// `awg syncconf` updates WireGuard cryptokey routing only and never touches kernel routes (N-1).
func syncPeerRoutes(
	ctx context.Context,
	target Target,
	iface, ifaceBlock string,
	existingPeers, finalPeers []agentv1.Peer,
) error {
	localSubnets := parseInterfaceSubnets(ifaceBlock)
	want := extractRoutedCIDRs(finalPeers, localSubnets)
	prev := extractRoutedCIDRs(existingPeers, localSubnets)
	if len(want) == 0 && len(prev) == 0 {
		return nil
	}

	wantSet := make(map[netip.Prefix]bool, len(want))
	for _, pfx := range want {
		wantSet[pfx] = true
	}
	prevSet := make(map[netip.Prefix]bool, len(prev))
	for _, pfx := range prev {
		prevSet[pfx] = true
		if wantSet[pfx] {
			continue
		}
		_, _ = target.Exec(ctx, ipRouteArgs("del", pfx, iface)...)
	}
	added := make([]netip.Prefix, 0, len(want))
	for _, pfx := range want {
		if _, err := target.Exec(ctx, ipRouteArgs("replace", pfx, iface)...); err != nil {
			for _, p := range added {
				if !prevSet[p] {
					_, _ = target.Exec(ctx, ipRouteArgs("del", p, iface)...)
				}
			}
			return fmt.Errorf("sync kernel route %s dev %s: %w", pfx, iface, err)
		}
		added = append(added, pfx)
	}
	return nil
}

func ipRouteArgs(action string, pfx netip.Prefix, iface string) []string {
	if pfx.Addr().Is6() {
		return []string{"ip", "-6", "route", action, pfx.String(), "dev", iface}
	}
	return []string{"ip", "route", action, pfx.String(), "dev", iface}
}

func parseInterfaceSubnets(ifaceBlock string) []netip.Prefix {
	var subnets []netip.Prefix
	for raw := range strings.SplitSeq(ifaceBlock, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "Address") {
			continue
		}
		for item := range strings.SplitSeq(v, ",") {
			pfx, err := netip.ParsePrefix(strings.TrimSpace(item))
			if err != nil {
				continue
			}
			subnets = append(subnets, pfx.Masked())
		}
	}
	return subnets
}

func extractRoutedCIDRs(peers []agentv1.Peer, localSubnets []netip.Prefix) []netip.Prefix {
	seen := make(map[netip.Prefix]bool)
	out := make([]netip.Prefix, 0)
	for _, peer := range peers {
		for item := range strings.SplitSeq(peer.AllowedIPs, ",") {
			s := strings.TrimSpace(item)
			if s == "" {
				continue
			}
			pfx, err := netip.ParsePrefix(s)
			if err != nil {
				continue
			}
			pfx = pfx.Masked()
			if pfx.Bits() == 0 {
				continue // Never install default routes (0.0.0.0/0 or ::/0) in the main table.
			}
			if isCoveredBySubnets(pfx, localSubnets) {
				continue
			}
			if !seen[pfx] {
				seen[pfx] = true
				out = append(out, pfx)
			}
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return strings.Compare(a.String(), b.String())
	})
	return out
}

func isCoveredBySubnets(pfx netip.Prefix, subnets []netip.Prefix) bool {
	for _, sub := range subnets {
		if pfx.Addr().Is4() == sub.Addr().Is4() && pfx.Bits() >= sub.Bits() && sub.Contains(pfx.Addr()) {
			return true
		}
	}
	return false
}
