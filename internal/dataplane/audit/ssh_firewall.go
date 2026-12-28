// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// nftChainRef identifies an nftables chain discovered in `nft list ruleset`.
type nftChainRef struct {
	family string
	table  string
	chain  string
}

// FindDropInputChainsWithoutPort parses `nft list ruleset` output and returns all ip/inet
// input base-chains with `policy drop` that do not already explicitly accept tcp dport <port>.
func FindDropInputChainsWithoutPort(ruleset string, port int) []nftChainRef {
	portStr := strconv.Itoa(port)
	var (
		chains     []nftChainRef
		fam, tbl   string
		chn        string
		inChain    bool
		isInput    bool
		policyDrop bool
		hasPort    bool
	)
	flush := func() {
		if inChain && isInput && policyDrop && !hasPort && (fam == "inet" || fam == "ip") && tbl != "" && chn != "" {
			chains = append(chains, nftChainRef{family: fam, table: tbl, chain: chn})
		}
		inChain, isInput, policyDrop, hasPort = false, false, false, false
	}
	for line := range strings.SplitSeq(ruleset, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "table "):
			flush()
			if p := strings.Fields(trim); len(p) >= 3 {
				fam, tbl = p[1], p[2]
			}
		case strings.HasPrefix(trim, "chain "):
			flush()
			if p := strings.Fields(trim); len(p) >= 2 {
				chn = p[1]
				inChain = true
				if strings.Contains(trim, "hook input") {
					isInput = true
				}
				if strings.Contains(trim, "policy drop") {
					policyDrop = true
				}
				if strings.Contains(trim, "tcp dport") && strings.Contains(trim, "accept") && ruleMentionsPort(trim, portStr) {
					hasPort = true
				}
				if strings.HasSuffix(trim, "}") {
					flush()
				}
			}
		case inChain && trim == "}":
			flush()
		case inChain:
			if strings.Contains(trim, "hook input") {
				isInput = true
			}
			if strings.Contains(trim, "policy drop") {
				policyDrop = true
			}
			if strings.Contains(trim, "tcp dport") && strings.Contains(trim, "accept") && ruleMentionsPort(trim, portStr) {
				hasPort = true
			}
		}
	}
	flush()
	return chains
}

func ruleMentionsPort(rule, portStr string) bool {
	_, rest, ok := strings.Cut(rule, "tcp dport")
	if !ok {
		return false
	}
	// Stop parsing before action/counter/comment clauses so packet counts never false-match ports (H-15).
	for tok := range strings.FieldsFuncSeq(rest, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '{' || r == '}' || r == ',' || r == ';'
	}) {
		switch tok {
		case "counter", "accept", "drop", "reject", "comment", "meta", "limit", "#":
			return false
		}
		if tok == portStr {
			return true
		}
	}
	return false
}

// defaultSyncFirewallPort opens TCP port in UFW and any active nftables default-deny input chain
// BEFORE sshd is reloaded. Returns a non-nil error if nftables blocks the port and cannot be updated.
func defaultSyncFirewallPort(ctx context.Context, port int) error {
	if _, err := exec.LookPath("ufw"); err == nil {
		if out, uErr := exec.CommandContext(ctx, "ufw", "status").Output(); uErr == nil && strings.Contains(string(out), "Status: active") {
			if allowOut, aErr := exec.CommandContext(ctx, "ufw", "allow", strconv.Itoa(port)+"/tcp").CombinedOutput(); aErr != nil { //nolint:gosec // validated integer port
				return fmt.Errorf("ufw allow %d/tcp: %w (%s)", port, aErr, strings.TrimSpace(string(allowOut)))
			}
		}
	}

	if _, err := exec.LookPath("nft"); err == nil {
		out, nErr := exec.CommandContext(ctx, "nft", "list", "ruleset").Output()
		if nErr != nil {
			return fmt.Errorf("nft list ruleset failed (fail-closed): %w", nErr)
		}
		chains := FindDropInputChainsWithoutPort(string(out), port)
		for _, c := range chains {
			if addOut, aErr := exec.CommandContext(ctx, "nft", "insert", "rule", c.family, c.table, c.chain, //nolint:gosec // validated nft chain ref and integer port
				"tcp", "dport", strconv.Itoa(port), "accept", "comment", `"nezia-ssh-port"`).CombinedOutput(); aErr != nil {
				return fmt.Errorf("nftables default-deny chain %s %s/%s blocks ssh port %d and failed to open: %w (%s)",
					c.family, c.table, c.chain, port, aErr, strings.TrimSpace(string(addOut)))
			}
		}
		if len(chains) > 0 {
			refreshPersistedInputNFT(port)
		}
	}
	return nil
}

// refreshPersistedInputNFT patches the persisted nezia-input.nft file in place so adding a new SSH port
// never wipes WANInterface, PortACLs, UntrustedVPNIfaces, AllowHTTP, or extra TCPPorts (H-15).
func refreshPersistedInputNFT(newSSHPort int) {
	raw, err := os.ReadFile(inputNFTPath)
	if err != nil {
		return
	}
	updated, changed := patchPersistedInputNFTSSHPort(string(raw), newSSHPort)
	if changed {
		_ = os.WriteFile(inputNFTPath, []byte(updated), 0o644)
	}
}

func patchPersistedInputNFTSSHPort(doc string, port int) (string, bool) {
	portStr := strconv.Itoa(port)
	lines := strings.Split(doc, "\n")
	inInput := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "chain input") {
			inInput = true
			continue
		}
		if inInput && trim == "}" {
			rule := fmt.Sprintf("\t\ttcp dport %d accept comment \"nezia-ssh-port\"", port)
			lines = append(lines[:i], append([]string{rule}, lines[i:]...)...)
			return strings.Join(lines, "\n"), true
		}
		if inInput && strings.Contains(trim, "tcp dport") && strings.Contains(trim, "accept") && ruleMentionsPort(trim, portStr) {
			return doc, false
		}
	}
	return doc, false
}

func syncFail2banSSHPort(ctx context.Context, jailPath string, port int) {
	if _, err := os.Stat(filepath.Dir(jailPath)); err != nil {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[sshd]\nenabled = true\nport = %d\nbackend = systemd\n", port)
	if hasBin("nft") {
		b.WriteString("banaction = nftables-multiport\n")
	}
	if err := os.WriteFile(jailPath, []byte(b.String()), 0o644); err == nil {
		_ = exec.CommandContext(ctx, "systemctl", "reload-or-restart", "fail2ban").Run()
	}
}

func syncSSHSocketUnit(ctx context.Context, port int) error {
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "ssh.socket").Run() != nil {
		return nil
	}
	const dropIn = "/etc/systemd/system/ssh.socket.d/99-nezia-port.conf"
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o750); err != nil {
		return fmt.Errorf("mkdir ssh.socket.d: %w", err)
	}
	content := fmt.Sprintf("[Socket]\nListenStream=\nListenStream=%d\n", port)
	if err := os.WriteFile(dropIn, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write ssh.socket drop-in: %w", err)
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("daemon-reload for ssh.socket: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "restart", "ssh.socket").CombinedOutput(); err != nil {
		return fmt.Errorf("restart ssh.socket: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
