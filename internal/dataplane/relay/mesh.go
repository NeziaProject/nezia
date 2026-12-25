// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"os/exec"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

var reMeshIface = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)

// SyncMesh reconciles isolated `table inet nezia_mesh` for native Roam P2P,
// Home LAN interface bridges, and TCP MSS clamping without touching user or Docker tables.
func SyncMesh(ctx context.Context, pol *agentv1.MeshPolicy, log *slog.Logger) (int, error) {
	if pol == nil || (!pol.MSSClamping && len(pol.P2PIfaces) == 0 && len(pol.Bridges) == 0) {
		_ = exec.CommandContext(ctx, "nft", "delete", "table", "inet", "nezia_mesh").Run()
		return 0, nil
	}
	doc, rules, err := RenderMeshNFT(pol)
	if err != nil {
		return 0, err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(doc)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		if log != nil {
			log.Warn("mesh nftables apply failed", "error", runErr, "output", strings.TrimSpace(string(out)))
		}
		return 0, fmt.Errorf("apply nezia_mesh nftables: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	return rules, nil
}

// RenderMeshNFT builds a validated, atomic nftables script for `table inet nezia_mesh`.
func RenderMeshNFT(pol *agentv1.MeshPolicy) (doc string, ruleCount int, err error) {
	if pol == nil {
		return "", 0, nil
	}
	var fwd strings.Builder
	for _, raw := range pol.P2PIfaces {
		iface := strings.TrimSpace(raw)
		if !reMeshIface.MatchString(iface) {
			return "", 0, fmt.Errorf("invalid mesh p2p interface %q", raw)
		}
		fmt.Fprintf(&fwd, "\t\tiifname %q oifname %q accept\n", iface, iface)
		ruleCount++
	}
	for _, br := range pol.Bridges {
		from := strings.TrimSpace(br.FromIface)
		to := strings.TrimSpace(br.ToIface)
		if !reMeshIface.MatchString(from) || !reMeshIface.MatchString(to) {
			return "", 0, fmt.Errorf("invalid mesh bridge interfaces %q -> %q", br.FromIface, br.ToIface)
		}
		v4, v6, pErr := splitValidCIDRs(br.DestCIDRs)
		if pErr != nil {
			return "", 0, pErr
		}
		switch {
		case len(v4) == 0 && len(v6) == 0:
			fmt.Fprintf(&fwd, "\t\tiifname %q oifname %q accept\n", from, to)
			ruleCount++
		default:
			if len(v4) > 0 {
				fmt.Fprintf(&fwd, "\t\tiifname %q oifname %q ip daddr { %s } accept\n", from, to, strings.Join(v4, ", "))
				ruleCount++
			}
			if len(v6) > 0 {
				fmt.Fprintf(&fwd, "\t\tiifname %q oifname %q ip6 daddr { %s } accept\n", from, to, strings.Join(v6, ", "))
				ruleCount++
			}
		}
		fmt.Fprintf(&fwd, "\t\tiifname %q oifname %q ct state established,related accept\n", to, from)
	}

	var b strings.Builder
	b.WriteString("table inet nezia_mesh\ndelete table inet nezia_mesh\ntable inet nezia_mesh {\n")
	if fwd.Len() > 0 {
		b.WriteString("\tchain forward {\n\t\ttype filter hook forward priority -5; policy accept;\n")
		b.WriteString(fwd.String())
		b.WriteString("\t}\n")
	}
	if pol.MSSClamping {
		b.WriteString("\tchain mangle_forward {\n\t\ttype filter hook forward priority mangle; policy accept;\n")
		b.WriteString("\t\ttcp flags syn tcp option maxseg size set rt mtu\n\t}\n")
		ruleCount++
	}
	b.WriteString("}\n")
	return b.String(), ruleCount, nil
}

func splitValidCIDRs(raw []string) (v4, v6 []string, err error) {
	for _, c := range raw {
		s := strings.TrimSpace(c)
		if s == "" {
			continue
		}
		pfx, pErr := netip.ParsePrefix(s)
		if pErr != nil {
			return nil, nil, fmt.Errorf("invalid mesh destination CIDR %q: %w", s, pErr)
		}
		if pfx.Addr().Is4() {
			v4 = append(v4, pfx.Masked().String())
		} else {
			v6 = append(v6, pfx.Masked().String())
		}
	}
	return v4, v6, nil
}
