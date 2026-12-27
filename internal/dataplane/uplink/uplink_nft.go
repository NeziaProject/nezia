// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	uplinkNFTPath      = "/etc/nftables.d/nezia-uplink.nft"
	uplinkForwardAllow = "0x4e5a"
)

var reUplinkIface = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)

// RenderUplinkNFT renders standalone `table inet nezia_uplink` providing NAT masquerade,
// forward mark 0x4e5a compatibility, and TCP MSS clamping for enabled Multi-Exit uplinks
// independently of Mode B Smart Entry (P1-2).
func RenderUplinkNFT(uplinkIfaces []string) (string, error) {
	seen := make(map[string]bool, len(uplinkIfaces))
	quoted := make([]string, 0, len(uplinkIfaces))
	for _, raw := range uplinkIfaces {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		if !reUplinkIface.MatchString(s) {
			return "", fmt.Errorf("invalid uplink interface name %q", raw)
		}
		seen[s] = true
		quoted = append(quoted, `"`+s+`"`)
	}
	if len(quoted) == 0 {
		return "", nil
	}
	setExpr := strings.Join(quoted, ", ")
	var b strings.Builder
	b.WriteString("table inet nezia_uplink\ndelete table inet nezia_uplink\ntable inet nezia_uplink {\n")
	b.WriteString("\tchain forward {\n\t\ttype filter hook forward priority -5; policy accept;\n")
	fmt.Fprintf(&b, "\t\toifname { %s } meta mark set %s accept\n", setExpr, uplinkForwardAllow)
	fmt.Fprintf(&b, "\t\tiifname { %s } ct state established,related meta mark set %s accept\n", setExpr, uplinkForwardAllow)
	fmt.Fprintf(&b, "\t\toifname { %s } tcp flags syn tcp option maxseg size set rt mtu\n", setExpr)
	fmt.Fprintf(&b, "\t\tiifname { %s } tcp flags syn tcp option maxseg size set rt mtu\n", setExpr)
	b.WriteString("\t}\n")
	b.WriteString("\tchain postrouting {\n\t\ttype nat hook postrouting priority srcnat; policy accept;\n")
	fmt.Fprintf(&b, "\t\toifname { %s } masquerade\n", setExpr)
	b.WriteString("\t}\n}\n")
	return b.String(), nil
}

// SyncUplinkNFT reconciles `table inet nezia_uplink` and persists /etc/nftables.d/nezia-uplink.nft.
func (m *Manager) SyncUplinkNFT(ctx context.Context, pol *agentv1.UplinksPolicy) error {
	if pol == nil || !pol.Enabled {
		_, _ = m.Runner.Run(ctx, "nft", "delete", "table", "inet", "nezia_uplink")
		_ = os.Remove(uplinkNFTPath)
		return nil
	}
	ifaces := make([]string, 0, len(pol.Uplinks))
	for i := range pol.Uplinks {
		if pol.Uplinks[i].Enabled {
			ifaces = append(ifaces, pol.Uplinks[i].Name)
		}
	}
	doc, err := RenderUplinkNFT(ifaces)
	if err != nil {
		return err
	}
	if doc == "" {
		_, _ = m.Runner.Run(ctx, "nft", "delete", "table", "inet", "nezia_uplink")
		_ = os.Remove(uplinkNFTPath)
		return nil
	}
	if m.NFTApply != nil {
		return m.NFTApply(ctx, doc)
	}
	if _, lookErr := exec.LookPath("nft"); lookErr != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(doc)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		return fmt.Errorf("apply nezia_uplink nftables: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	if os.MkdirAll(filepath.Dir(uplinkNFTPath), 0o750) == nil {
		_ = os.WriteFile(uplinkNFTPath, []byte(doc), 0o644)
	}
	return nil
}
