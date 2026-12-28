// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

var reNFTIface = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,15}$`)

// RefreshInputNFTIfPresent re-renders and reapplies `table inet nezia_input` whenever the table
// already exists on the host (e.g. from bootstrap/harden) so toggling Fleet mTLS (`HasMTLS`),
// PortACLs, or UntrustedVPNIfaces immediately syncs firewall rules without manual harden (P0-2, N-2).
func RefreshInputNFTIfPresent(ctx context.Context, opts *D47Options, log *slog.Logger) (bool, error) {
	if opts == nil || opts.DockerSafe || hasBin("docker") || !hasBin("nft") {
		return false, nil
	}
	present := false
	if _, err := os.Stat(inputNFTPath); err == nil {
		present = true
	} else if out, err := exec.CommandContext(ctx, "nft", "list", "table", "inet", "nezia_input").Output(); err == nil && len(out) > 0 {
		present = true
	}
	if !present {
		return false, nil
	}
	sshPorts := CollectSSHPorts(ctx)
	udpPorts := append(collectLocalVPNPorts(), opts.ExtraUDPPorts...)
	inCfg := &InputFirewallConfig{
		SSHPorts:           sshPorts,
		UDPPorts:           udpPorts,
		TCPPorts:           opts.ExtraTCPPorts,
		PortACLs:           opts.PortACLs,
		UntrustedVPNIfaces: opts.UntrustedVPNIfaces,
		WANInterface:       detectDefaultWAN(ctx),
		AllowHTTP:          strings.TrimSpace(opts.PublicDomain) != "",
		HasMTLS:            opts.HasMTLS,
	}
	doc, err := RenderDefaultDenyInputNFT(inCfg)
	if err != nil {
		if log != nil {
			log.Warn("nezia_input refresh skipped (fail-closed)", "reason", err)
		}
		return false, err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(doc)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		return false, fmt.Errorf("apply refreshed nezia_input: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	persistNFTAndBootRestore(ctx, inputNFTPath, doc)
	return true, nil
}

func detectDefaultWAN(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "ip", "-4", "route", "show", "default").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "dev" {
			return sanitizeNFTIface(fields[i+1])
		}
	}
	return ""
}

func sanitizeNFTIface(raw string) string {
	s := strings.TrimSpace(raw)
	if !reNFTIface.MatchString(s) {
		return ""
	}
	return s
}

func sanitizeNFTIfaces(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		if s := sanitizeNFTIface(raw); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func quoteNFTList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = `"` + s + `"`
	}
	return strings.Join(quoted, ", ")
}
