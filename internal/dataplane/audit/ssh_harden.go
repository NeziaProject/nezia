// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	defaultSSHDropInPath = "/etc/ssh/sshd_config.d/00-nezia-hardening.conf"
	legacySSHDropInPath  = "/etc/ssh/sshd_config.d/99-nezia-hardening.conf"
	defaultFail2banJail  = "/etc/fail2ban/jail.d/99-nezia-ssh.conf"
)

// SSHHardenHooks allows unit tests to override filesystem paths and sshd validation/reload.
type SSHHardenHooks struct {
	AuthorizedKeysPath string
	DropInPath         string
	Fail2banJailPath   string
	ValidateSSHD       func(ctx context.Context) error
	ReloadSSHD         func(ctx context.Context) error
	SyncFirewallPort   func(ctx context.Context, port int) error
}

// ApplySSHHardening applies Zero-SSH OpenSSH hardening with fail-closed validation.
// It refuses to disable password authentication unless at least one valid public key exists
// in authorized_keys, validates with `sshd -t`, and rolls back on any syntax failure.
func ApplySSHHardening(ctx context.Context, spec *agentv1.SSHHardenSpec, hooks *SSHHardenHooks) (string, error) {
	if spec == nil {
		return "", errors.New("empty SSH hardening spec")
	}
	if spec.SSHPort != 0 && (spec.SSHPort < 22 || spec.SSHPort > 65535) {
		return "", fmt.Errorf("invalid ssh_port %d (must be 22..65535)", spec.SSHPort)
	}
	if !spec.DisablePasswordAuth && spec.SSHPort == 0 && strings.TrimSpace(spec.AuthorizedKey) == "" {
		return "", errors.New("nothing to change in SSH hardening spec")
	}

	h := resolveSSHHardenHooks(hooks)
	var changes []string

	if key := strings.TrimSpace(spec.AuthorizedKey); key != "" {
		if !IsValidSSHPublicKey(key) {
			return "", errors.New("invalid SSH public key format (expected ssh-ed25519/ssh-rsa/ecdsa-sha2-*)")
		}
		added, err := appendAuthorizedKey(h.AuthorizedKeysPath, key)
		if err != nil {
			return "", fmt.Errorf("install authorized_key: %w", err)
		}
		if added {
			changes = append(changes, "key:added")
		} else {
			changes = append(changes, "key:present")
		}
	}

	if spec.DisablePasswordAuth {
		if CountAuthorizedKeys(h.AuthorizedKeysPath) == 0 {
			return "", errors.New("refusing to disable SSH password auth: no authorized SSH keys found for root")
		}
	}

	if spec.DisablePasswordAuth || spec.SSHPort > 0 {
		// Fail-closed: open new SSH port in UFW/nftables BEFORE reloading sshd (H-06).
		if spec.SSHPort > 0 && h.SyncFirewallPort != nil {
			if fwErr := h.SyncFirewallPort(ctx, spec.SSHPort); fwErr != nil {
				return "", fmt.Errorf("sync firewall before ssh port change: %w", fwErr)
			}
		}
		if err := applySSHDDropIn(ctx, spec, h); err != nil {
			return "", err
		}
		if spec.DisablePasswordAuth {
			changes = append(changes, "password_auth:off")
		}
		if spec.SSHPort > 0 {
			if h.DropInPath == defaultSSHDropInPath {
				if sockErr := syncSSHSocketUnit(ctx, spec.SSHPort); sockErr != nil {
					return "", fmt.Errorf("sync ssh.socket port %d: %w", spec.SSHPort, sockErr)
				}
			}
			changes = append(changes, "port:"+strconv.Itoa(spec.SSHPort))
			syncFail2banSSHPort(ctx, h.Fail2banJailPath, spec.SSHPort)
		}
	}

	return "ssh-harden:" + strings.Join(changes, ","), nil
}

func resolveSSHHardenHooks(in *SSHHardenHooks) SSHHardenHooks {
	var h SSHHardenHooks
	if in != nil {
		h = *in
	}
	if h.AuthorizedKeysPath == "" {
		h.AuthorizedKeysPath = defaultRootAuthorizedKeysPath
	}
	if h.DropInPath == "" {
		h.DropInPath = defaultSSHDropInPath
	}
	if h.Fail2banJailPath == "" {
		h.Fail2banJailPath = defaultFail2banJail
	}
	if h.ValidateSSHD == nil {
		h.ValidateSSHD = defaultValidateSSHD
	}
	if h.ReloadSSHD == nil {
		h.ReloadSSHD = defaultReloadSSHD
	}
	if h.SyncFirewallPort == nil {
		h.SyncFirewallPort = defaultSyncFirewallPort
	}
	return h
}

func appendAuthorizedKey(path, key string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	existing, err := os.ReadFile(path) //nolint:gosec // controlled authorized_keys path
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	keyFields := strings.Fields(key)
	for line := range strings.SplitSeq(string(existing), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 2 && f[0] == keyFields[0] && f[1] == keyFields[1] {
			return false, nil
		}
	}
	var b strings.Builder
	b.Write(existing)
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString(key)
	b.WriteByte('\n')
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return false, err
	}
	return true, nil
}

func applySSHDDropIn(ctx context.Context, spec *agentv1.SSHHardenSpec, h SSHHardenHooks) error {
	if err := os.MkdirAll(filepath.Dir(h.DropInPath), 0o750); err != nil {
		return fmt.Errorf("create sshd_config.d: %w", err)
	}
	prev, prevErr := os.ReadFile(h.DropInPath)
	hadPrev := prevErr == nil

	// Merge with existing drop-in settings so changing only port preserves PasswordAuthentication no and vice versa (H-15).
	disablePass := spec.DisablePasswordAuth
	sshPort := spec.SSHPort
	if hadPrev {
		prevPassOff, prevPort := parseExistingDropIn(string(prev))
		if !disablePass && prevPassOff {
			disablePass = true
		}
		if sshPort == 0 && prevPort > 0 {
			sshPort = prevPort
		}
	}

	var doc strings.Builder
	doc.WriteString("# Managed by Nezia Zero-SSH Hardening\n")
	if disablePass {
		doc.WriteString("PasswordAuthentication no\n")
		doc.WriteString("KbdInteractiveAuthentication no\n")
		doc.WriteString("ChallengeResponseAuthentication no\n")
		doc.WriteString("PubkeyAuthentication yes\n")
		doc.WriteString("PermitRootLogin prohibit-password\n")
	}
	if sshPort > 0 {
		fmt.Fprintf(&doc, "Port %d\n", sshPort)
	}

	if err := os.WriteFile(h.DropInPath, []byte(doc.String()), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", h.DropInPath, err)
	}
	// Clean up superseded 99-nezia-hardening.conf so 00-nezia-hardening.conf wins over 50-cloud-init.conf.
	if h.DropInPath == defaultSSHDropInPath {
		if leg, legErr := os.ReadFile(legacySSHDropInPath); legErr == nil && strings.Contains(string(leg), "Managed by Nezia") {
			_ = os.Remove(legacySSHDropInPath)
		}
	}
	if err := h.ValidateSSHD(ctx); err != nil {
		rollbackFile(h.DropInPath, prev, hadPrev)
		return fmt.Errorf("sshd -t validation failed (rolled back): %w", err)
	}
	if err := h.ReloadSSHD(ctx); err != nil {
		rollbackFile(h.DropInPath, prev, hadPrev)
		return fmt.Errorf("reload sshd failed (rolled back): %w", err)
	}
	return nil
}

func rollbackFile(path string, prev []byte, hadPrev bool) {
	if hadPrev {
		_ = os.WriteFile(path, prev, 0o644)
	} else {
		_ = os.Remove(path)
	}
}

func defaultValidateSSHD(ctx context.Context) error {
	bin, err := findSSHDBinary()
	if err != nil {
		return errors.New("sshd binary not found")
	}
	out, err := exec.CommandContext(ctx, bin, "-t").CombinedOutput() //nolint:gosec // fixed sshd -t check
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func defaultReloadSSHD(ctx context.Context) error {
	for _, svc := range []string{"ssh", "sshd"} {
		if err := exec.CommandContext(ctx, "systemctl", "reload", svc).Run(); err == nil { //nolint:gosec // fixed service names
			return nil
		}
	}
	for _, svc := range []string{"ssh", "sshd"} {
		if err := exec.CommandContext(ctx, "systemctl", "restart", svc).Run(); err == nil { //nolint:gosec // fixed service names
			return nil
		}
	}
	return errors.New("failed to reload ssh/sshd systemd unit")
}
