// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// inspectSSH populates SSHPort, SSHPasswordAuthOff, and SSHAuthorizedKeysCount
// using `sshd -T` (falling back to /etc/ssh/sshd_config*) and /root/.ssh/authorized_keys.
// Standard port 22 is valid and never flagged as an issue when key-only auth is active.
func inspectSSH(ctx context.Context, sa *agentv1.SystemAudit) {
	sa.SSHPort = 22
	sa.SSHAuthorizedKeysCount = CountAuthorizedKeys(defaultRootAuthorizedKeysPath)
	if sshdPath, err := findSSHDBinary(); err == nil {
		if out, runErr := exec.CommandContext(ctx, sshdPath, "-T").Output(); runErr == nil { //nolint:gosec // fixed sshd -T probe
			ParseSSHEffectiveConfig(string(out), sa)
			return
		}
	}
	parseSSHConfigFiles(sa)
}

const defaultRootAuthorizedKeysPath = "/root/.ssh/authorized_keys"

// IsValidSSHPublicKey validates that a single authorized_keys line parses cleanly as a
// standard OpenSSH public key without options or multi-line injection (H-15).
func IsValidSSHPublicKey(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.ContainsAny(trimmed, "\r\n") {
		return false
	}
	pub, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(trimmed))
	if err != nil || pub == nil || len(opts) > 0 || strings.TrimSpace(string(rest)) != "" {
		return false
	}
	switch pub.Type() {
	case "ssh-ed25519", "ssh-rsa",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com":
		return true
	default:
		return false
	}
}

// CountAuthorizedKeys counts valid OpenSSH public keys in the given authorized_keys file.
func CountAuthorizedKeys(path string) int {
	raw, err := os.ReadFile(path) //nolint:gosec // controlled authorized_keys path
	if err != nil {
		return 0
	}
	count := 0
	for line := range strings.SplitSeq(string(raw), "\n") {
		if IsValidSSHPublicKey(line) {
			count++
		}
	}
	return count
}

func findSSHDBinary() (string, error) {
	if p, err := exec.LookPath("sshd"); err == nil {
		return p, nil
	}
	for _, cand := range []string{"/usr/sbin/sshd", "/sbin/sshd"} {
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	return "", os.ErrNotExist
}

// ParseSSHEffectiveConfig parses `sshd -T` key-value lines into SystemAudit.
func ParseSSHEffectiveConfig(raw string, sa *agentv1.SystemAudit) {
	port := 0
	passAuth := ""
	kbdAuth := ""
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.ToLower(fields[1])
		switch key {
		case "port":
			if port == 0 {
				if n, err := strconv.Atoi(val); err == nil && n > 0 && n <= 65535 {
					port = n
				}
			}
		case "passwordauthentication":
			if passAuth == "" {
				passAuth = val
			}
		case "kbdinteractiveauthentication", "challengeresponseauthentication":
			if kbdAuth == "" {
				kbdAuth = val
			}
		}
	}
	if port > 0 {
		sa.SSHPort = port
	}
	sa.SSHPasswordAuthOff = passAuth == "no" && kbdAuth != "yes"
}

// CollectSSHPorts returns all active OpenSSH listening ports discovered via ssh.socket,
// `sshd -T`, and /etc/ssh/sshd_config* so default-deny firewalls never lock out operators.
func CollectSSHPorts(ctx context.Context) []int {
	var ports []int
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "ssh.socket").Run() == nil {
		if out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "Listen", "--value", "ssh.socket").Output(); err == nil {
			ports = append(ports, parseSystemdSocketPorts(string(out))...)
		}
	}
	if sshdPath, err := findSSHDBinary(); err == nil {
		if out, runErr := exec.CommandContext(ctx, sshdPath, "-T").Output(); runErr == nil { //nolint:gosec // fixed sshd -T probe
			ports = append(ports, parseAllSSHPorts(string(out))...)
		}
	}
	if len(ports) == 0 {
		var sa agentv1.SystemAudit
		parseSSHConfigFiles(&sa)
		if sa.SSHPort > 0 {
			ports = append(ports, sa.SSHPort)
		}
	}
	return uniqueValidPorts(ports)
}

func parseAllSSHPorts(raw string) []int {
	var ports []int
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "port") {
			if n, err := strconv.Atoi(fields[1]); err == nil && n > 0 && n <= 65535 {
				ports = append(ports, n)
			}
		}
	}
	return ports
}

func parseSystemdSocketPorts(raw string) []int {
	var ports []int
	for tok := range strings.FieldsSeq(raw) {
		s := tok
		if _, after, ok := strings.CutLast(tok, ":"); ok {
			s = after
		}
		if n, err := strconv.Atoi(strings.Trim(s, "[]()")); err == nil && n > 0 && n <= 65535 {
			ports = append(ports, n)
		}
	}
	return ports
}

func parseSSHConfigFiles(sa *agentv1.SystemAudit) {
	var paths []string
	if matches, err := filepath.Glob("/etc/ssh/sshd_config.d/*.conf"); err == nil {
		sort.Strings(matches)
		paths = append(paths, matches...)
	}
	paths = append(paths, "/etc/ssh/sshd_config")

	var combined strings.Builder
	for _, p := range paths {
		raw, err := os.ReadFile(p) //nolint:gosec // reads system OpenSSH config paths only
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			combined.WriteString(t)
			combined.WriteByte('\n')
		}
	}
	if combined.Len() > 0 {
		ParseSSHEffectiveConfig(combined.String(), sa)
	}
}

func parseExistingDropIn(raw string) (passOff bool, port int) {
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if strings.EqualFold(f[0], "PasswordAuthentication") && strings.EqualFold(f[1], "no") {
			passOff = true
		}
		if strings.EqualFold(f[0], "Port") {
			if p, err := strconv.Atoi(f[1]); err == nil && p >= 22 && p <= 65535 {
				port = p
			}
		}
	}
	return passOff, port
}
