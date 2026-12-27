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
	v4Set := make(map[string]bool)
	v6Set := make(map[string]bool)
	for _, raw := range pol.AllowedIPs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if pfx, pErr := netip.ParsePrefix(s); pErr == nil {
			if pfx.Addr().Is4() {
				v4Set[pfx.Masked().String()] = true
			} else {
				v6Set[pfx.Masked().String()] = true
			}
			continue
		}
		addr, aErr := netip.ParseAddr(s)
		if aErr != nil {
			return "", 0, fmt.Errorf("invalid mTLS allowlist IP %q: %w", raw, aErr)
		}
		addr = addr.Unmap()
		if addr.Is4() {
			v4Set[addr.String()] = true
		} else {
			v6Set[addr.String()] = true
		}
	}

	v4 := sortedKeys(v4Set)
	v6 := sortedKeys(v6Set)

	var b strings.Builder
	b.WriteString("table inet nezia_mtls\ndelete table inet nezia_mtls\ntable inet nezia_mtls {\n")
	b.WriteString("\tchain input {\n\t\ttype filter hook input priority -100; policy accept;\n")
	fmt.Fprintf(&b, "\t\tiifname \"lo\" tcp dport %d meta mark set %s accept\n", pol.Port, MTLSAllowMark)
	fmt.Fprintf(&b, "\t\tiifname { \"awg*\", \"wg*\" } tcp dport %d meta mark set %s accept\n", pol.Port, MTLSAllowMark)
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

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
