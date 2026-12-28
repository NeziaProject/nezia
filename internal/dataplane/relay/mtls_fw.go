// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	// MTLSAllowMark is set by table inet nezia_mtls (prio -100) on allowlisted mTLS flows
	// so table inet nezia_input (prio 0, policy drop) accepts them without dropping fleet agents.
	MTLSAllowMark = "0x4e5a4d54"
	mtlsNFTPath   = "/etc/nftables.d/nezia-mtls.nft"
)

// SyncMTLSFirewall reconciles isolated `table inet nezia_mtls` (priority -100) allowing
// tcp dport <port> strictly from loopback, VPN interfaces, and enrolled remote node IPs (H-03).
func SyncMTLSFirewall(ctx context.Context, pol *agentv1.MTLSFirewallPolicy, log *slog.Logger) (int, error) {
	if pol == nil || !pol.Enabled || pol.Port < 1 || pol.Port > 65535 {
		_ = exec.CommandContext(ctx, "nft", "delete", "table", "inet", "nezia_mtls").Run()
		_ = os.Remove(mtlsNFTPath)
		return 0, nil
	}
	doc, count, err := RenderMTLSFirewallNFT(pol)
	if err != nil {
		return 0, err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(doc)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		if log != nil {
			log.Warn("nezia_mtls nftables apply failed", "error", runErr, "output", strings.TrimSpace(string(out)))
		}
		return 0, fmt.Errorf("apply nezia_mtls nftables: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	if mkErr := os.MkdirAll(filepath.Dir(mtlsNFTPath), 0o750); mkErr == nil {
		_ = os.WriteFile(mtlsNFTPath, []byte(doc), 0o644)
	}
	return count, nil
}

// RenderMTLSFirewallNFT renders an atomic nftables script for `table inet nezia_mtls`.
func RenderMTLSFirewallNFT(pol *agentv1.MTLSFirewallPolicy) (doc string, allowedCount int, err error) {
	if pol == nil || pol.Port < 1 || pol.Port > 65535 {
		return "", 0, errors.New("invalid mTLS firewall port")
	}
	var v4Pfxs, v6Pfxs []netip.Prefix
	for _, raw := range pol.AllowedIPs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		var pfx netip.Prefix
		if p, pErr := netip.ParsePrefix(s); pErr == nil {
			pfx = p.Masked()
		} else if a, aErr := netip.ParseAddr(s); aErr == nil {
			a = a.Unmap()
			bits := 128
			if a.Is4() {
				bits = 32
			}
			pfx = netip.PrefixFrom(a, bits)
		} else {
			return "", 0, fmt.Errorf("invalid mTLS allowlist IP %q: %w", raw, aErr)
		}
		if pfx.Addr().Is4() {
			v4Pfxs = append(v4Pfxs, pfx)
		} else {
			v6Pfxs = append(v6Pfxs, pfx)
		}
	}

	v4 := formatDistinctPrefixes(v4Pfxs)
	v6 := formatDistinctPrefixes(v6Pfxs)

	var b strings.Builder
	b.WriteString("table inet nezia_mtls\ndelete table inet nezia_mtls\ntable inet nezia_mtls {\n")
	b.WriteString("\tchain input {\n\t\ttype filter hook input priority -100; policy accept;\n")
	fmt.Fprintf(&b, "\t\tiifname \"lo\" tcp dport %d meta mark set %s accept\n", pol.Port, MTLSAllowMark)
	fmt.Fprintf(&b, "\t\tiifname \"awg*\" tcp dport %d meta mark set %s accept\n", pol.Port, MTLSAllowMark)
	fmt.Fprintf(&b, "\t\tiifname \"wg*\" tcp dport %d meta mark set %s accept\n", pol.Port, MTLSAllowMark)
	if len(v4) > 0 {
		fmt.Fprintf(&b, "\t\tip saddr { %s } tcp dport %d meta mark set %s accept\n", strings.Join(v4, ", "), pol.Port, MTLSAllowMark)
	}
	if len(v6) > 0 {
		fmt.Fprintf(&b, "\t\tip6 saddr { %s } tcp dport %d meta mark set %s accept\n", strings.Join(v6, ", "), pol.Port, MTLSAllowMark)
	}
	fmt.Fprintf(&b, "\t\ttcp dport %d drop\n", pol.Port)
	fmt.Fprintf(&b, "\t\tudp dport %d drop\n", pol.Port)
	b.WriteString("\t}\n}\n")
	return b.String(), len(v4) + len(v6), nil
}

// formatDistinctPrefixes drops overlapping sub-prefixes so nftables never fails with
// "conflicting intervals" when both an IP and its parent CIDR are allowlisted (H-09).
func formatDistinctPrefixes(in []netip.Prefix) []string {
	sort.Slice(in, func(i, j int) bool {
		if in[i].Bits() != in[j].Bits() {
			return in[i].Bits() < in[j].Bits()
		}
		return in[i].String() < in[j].String()
	})
	kept := make([]netip.Prefix, 0, len(in))
	for _, p := range in {
		covered := false
		for _, k := range kept {
			if k.Contains(p.Addr()) && k.Bits() <= p.Bits() {
				covered = true
				break
			}
		}
		if !covered {
			kept = append(kept, p)
		}
	}
	out := make([]string, 0, len(kept))
	for _, p := range kept {
		if p.IsSingleIP() {
			out = append(out, p.Addr().String())
		} else {
			out = append(out, p.String())
		}
	}
	sort.Strings(out)
	return out
}
