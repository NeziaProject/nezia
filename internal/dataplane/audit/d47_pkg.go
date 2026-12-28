// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const aptAutoUpgradesPath = "/etc/apt/apt.conf.d/20auto-upgrades"

const aptAutoUpgradesBody = `APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
`

func ensureFail2ban(ctx context.Context, log *slog.Logger) (enabled bool, errMsg string) {
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "fail2ban").Run() == nil {
		return false, ""
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		switch {
		case hasBin("apt-get"):
			_ = exec.CommandContext(cctx, "apt-get", "update", "-qq").Run()
			icmd := exec.CommandContext(cctx, "apt-get", "install", "-y", "-qq", "fail2ban")
			icmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			if iErr := runShortErr(icmd); iErr != "" {
				if log != nil {
					log.Warn("fail2ban install failed", "error", iErr)
				}
				return false, iErr
			}
		case hasBin("dnf"):
			if iErr := runShortErr(exec.CommandContext(cctx, "dnf", "install", "-y", "-q", "fail2ban")); iErr != "" {
				return false, iErr
			}
		default:
			return false, "no-pkg-mgr"
		}
	}
	if stErr := runShortErr(exec.CommandContext(cctx, "systemctl", "enable", "--now", "fail2ban")); stErr != "" {
		if log != nil {
			log.Warn("fail2ban start failed", "error", stErr)
		}
		return false, stErr
	}
	return true, ""
}

// ensureUnattendedUpgrades installs and enables automatic security updates on Debian/Ubuntu
// hosts during D-47 hardening without enabling unexpected automatic reboots (N-5).
func ensureUnattendedUpgrades(ctx context.Context, log *slog.Logger) (enabled bool, errMsg string) {
	if !hasBin("apt-get") {
		return false, ""
	}
	if exec.CommandContext(ctx, "systemctl", "is-enabled", "--quiet", "unattended-upgrades").Run() == nil {
		if _, err := os.Stat(aptAutoUpgradesPath); err == nil {
			return false, ""
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if _, err := exec.LookPath("unattended-upgrade"); err != nil {
		_ = exec.CommandContext(cctx, "apt-get", "update", "-qq").Run()
		icmd := exec.CommandContext(cctx, "apt-get", "install", "-y", "-qq", "unattended-upgrades")
		icmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if iErr := runShortErr(icmd); iErr != "" {
			if log != nil {
				log.Warn("unattended-upgrades install failed", "error", iErr)
			}
			return false, iErr
		}
	}
	if os.MkdirAll(filepath.Dir(aptAutoUpgradesPath), 0o750) == nil {
		if wErr := os.WriteFile(aptAutoUpgradesPath, []byte(aptAutoUpgradesBody), 0o644); wErr != nil {
			return false, wErr.Error()
		}
	}
	_ = exec.CommandContext(cctx, "systemctl", "enable", "--now", "unattended-upgrades").Run()
	_ = exec.CommandContext(cctx, "systemctl", "enable", "--now", "apt-daily-upgrade.timer").Run()
	return true, ""
}
