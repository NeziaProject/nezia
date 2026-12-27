// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
)

// RefreshInputNFTIfPresent re-renders and reapplies `table inet nezia_input` whenever the table
// already exists on the host (e.g. from bootstrap/harden) so toggling Fleet mTLS (`HasMTLS`)
// immediately adds or removes `meta mark 0x4e5a4d54 accept` without requiring a manual harden call (P0-2).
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
		SSHPorts:  sshPorts,
		UDPPorts:  udpPorts,
		TCPPorts:  opts.ExtraTCPPorts,
		PortACLs:  opts.PortACLs,
		AllowHTTP: strings.TrimSpace(opts.PublicDomain) != "",
		HasMTLS:   opts.HasMTLS,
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
