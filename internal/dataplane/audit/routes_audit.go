// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// CheckPeerRoutedCIDRs verifies that every non-default peer AllowedIPs CIDR outside the
// interface's connected subnet currently resolves via `dev <iface>` in the Linux routing table (N-1).
func CheckPeerRoutedCIDRs(ctx context.Context, iface string, ifaceMap map[string]string, peers []agentv1.AdoptedPeer) []string {
	if strings.TrimSpace(iface) == "" || len(peers) == 0 {
		return nil
	}
	cidrs := CollectPeerRoutedCIDRs(ifaceMap["Address"], peers)
	if len(cidrs) == 0 {
		return nil
	}
	var warnings []string
	for _, pfx := range cidrs {
		probeIP := probeIPForPrefix(pfx)
		args := []string{"route", "get", probeIP.String()}
		if probeIP.Is6() {
			args = append([]string{"-6"}, args...)
		}
		out, err := exec.CommandContext(ctx, "ip", args...).Output() //nolint:gosec // validated netip.Addr passed to fixed ip binary
		if err != nil || !RouteOutputMatchesIface(string(out), iface) {
			warnings = append(warnings, fmt.Sprintf(
				"routed_cidrs %s is not routed via dev %s in kernel table (re-sync node or run: ip route replace %s dev %s)",
				pfx, iface, pfx, iface,
			))
		}
	}
	return warnings
}

// CollectPeerRoutedCIDRs returns sorted, deduplicated peer CIDRs outside ifaceAddress's connected subnets.
func CollectPeerRoutedCIDRs(ifaceAddress string, peers []agentv1.AdoptedPeer) []netip.Prefix {
	var localSubnets []netip.Prefix
	for item := range strings.SplitSeq(ifaceAddress, ",") {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(item)); err == nil {
			localSubnets = append(localSubnets, pfx.Masked())
		}
	}
	seen := make(map[netip.Prefix]bool)
	var out []netip.Prefix
	for _, p := range peers {
		for item := range strings.SplitSeq(p.AllowedIPs, ",") {
			pfx, err := netip.ParsePrefix(strings.TrimSpace(item))
			if err != nil {
				continue
			}
			pfx = pfx.Masked()
			if pfx.Bits() == 0 {
				continue
			}
			covered := false
			for _, sub := range localSubnets {
				if pfx.Addr().Is4() == sub.Addr().Is4() && pfx.Bits() >= sub.Bits() && sub.Contains(pfx.Addr()) {
					covered = true
					break
				}
			}
			if covered || seen[pfx] {
				continue
			}
			seen[pfx] = true
			out = append(out, pfx)
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return strings.Compare(a.String(), b.String())
	})
	return out
}

// RouteOutputMatchesIface reports whether `ip route get <ip>` output routes via `dev <iface>`.
func RouteOutputMatchesIface(raw, iface string) bool {
	fields := strings.Fields(raw)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "dev" && fields[i+1] == iface {
			return true
		}
	}
	return false
}

func probeIPForPrefix(pfx netip.Prefix) netip.Addr {
	addr := pfx.Addr()
	if addr.Is4() && pfx.Bits() < 31 {
		b := addr.As4()
		b[3] |= 1
		return netip.AddrFrom4(b)
	}
	return addr
}
