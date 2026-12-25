// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// ApplyBaselineD47 applies safe host-level D-47 hardening (persistent BBR, IP forwarding,
// CVE-2026-98432 nftables rule, low-RAM 1G swapfile, and Fail2Ban brute-force protection).
// When dockerSafe is true (Nezia Lite), Docker iptables-nft chains are preserved untouched.
func ApplyBaselineD47(ctx context.Context, dockerSafe bool, log *slog.Logger) []string {
	var applied []string
	sysctlPairs := []string{
		"net.core.default_qdisc=fq",
		"net.ipv4.tcp_congestion_control=bbr",
		"net.ipv4.ip_forward=1",
	}
	for _, kv := range sysctlPairs {
		if err := exec.CommandContext(ctx, "sysctl", "-w", kv).Run(); err == nil { //nolint:gosec // fixed sysctl constants
			applied = append(applied, kv)
		}
	}
	_ = os.WriteFile("/etc/sysctl.d/99-nezia-d47.conf", []byte(strings.Join(sysctlPairs, "\n")+"\n"), 0o644)

	nftDoc := "table inet nezia_d47\ndelete table inet nezia_d47\ntable inet nezia_d47 {\n" +
		"\tchain input {\n\t\ttype filter hook input priority -150; policy accept;\n" +
		"\t\tip hdrlength != 5 drop\n\t}\n}\n"
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(nftDoc)
	if err := cmd.Run(); err == nil {
		if dockerSafe {
			applied = append(applied, "nft:d47-docker-safe")
		} else {
			applied = append(applied, "nft:d47-cve-2026-98432")
		}
	} else if log != nil {
		log.Warn("d47 nftables baseline skipped", "docker_safe", dockerSafe, "error", err)
	}

	if ok, reason := ensureLowRAMSwap(ctx, log); ok {
		applied = append(applied, "swap:1G")
	} else if reason != "" {
		applied = append(applied, "swap:err("+reason+")")
	}
	if ok, reason := ensureFail2ban(ctx, log); ok {
		applied = append(applied, "fail2ban:active")
	} else if reason != "" {
		applied = append(applied, "fail2ban:err("+reason+")")
	}
	return applied
}

func ensureLowRAMSwap(ctx context.Context, log *slog.Logger) (enabled bool, errMsg string) {
	var sa agentv1.SystemAudit
	fillHostResources(&sa)
	if sa.RAMTotalMB == 0 || sa.RAMTotalMB > 1024 || sa.SwapTotalMB > 0 {
		return false, ""
	}
	if sa.DiskFreeGB < 3.0 {
		return false, "low-disk"
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	created := false
	if _, err := os.Stat("/swapfile"); os.IsNotExist(err) {
		if err := exec.CommandContext(cctx, "fallocate", "-l", "1G", "/swapfile").Run(); err != nil {
			if ddErr := runShortErr(exec.CommandContext(cctx, "dd", "if=/dev/zero", "of=/swapfile", "bs=1M", "count=1024", "status=none")); ddErr != "" {
				if log != nil {
					log.Warn("low-ram swapfile allocation failed", "error", ddErr)
				}
				return false, ddErr
			}
		}
		_ = os.Chmod("/swapfile", 0o600)
		if mkErr := runShortErr(exec.CommandContext(cctx, "mkswap", "/swapfile")); mkErr != "" {
			_ = os.Remove("/swapfile")
			return false, mkErr
		}
		created = true
	}
	if swErr := runShortErr(exec.CommandContext(cctx, "swapon", "/swapfile")); swErr != "" {
		if created {
			_ = os.Remove("/swapfile")
		}
		if log != nil {
			log.Warn("low-ram swapon failed", "error", swErr)
		}
		return false, swErr
	}
	if fstab, err := os.ReadFile("/etc/fstab"); err == nil && !strings.Contains(string(fstab), "/swapfile") {
		if f, openErr := os.OpenFile("/etc/fstab", os.O_APPEND|os.O_WRONLY, 0o644); openErr == nil {
			_, _ = f.WriteString("\n/swapfile none swap sw 0 0\n")
			_ = f.Close()
		}
	}
	return true, ""
}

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

func runShortErr(cmd *exec.Cmd) string {
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(out.String())
	if msg == "" {
		msg = err.Error()
	}
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, ";", " ")
	msg = strings.ReplaceAll(msg, ",", " ")
	if len(msg) > 90 {
		msg = msg[len(msg)-90:]
	}
	return msg
}

func hasBin(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
