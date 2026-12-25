// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// InspectSystem collects D-47 host security posture and live CPU/RAM/Disk/Uptime telemetry.
func InspectSystem(ctx context.Context) agentv1.SystemAudit {
	sa := agentv1.SystemAudit{DpkgClean: true}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		sa.KernelVersion = strings.TrimSpace(string(b))
	}
	if _, err := os.Stat("/sys/module/amneziawg"); err == nil {
		sa.AWGKmodLoaded = true
		if vb, vErr := os.ReadFile("/sys/module/amneziawg/version"); vErr == nil {
			sa.AWGKmodVersion = strings.TrimSpace(string(vb))
		}
	}
	if b, err := os.ReadFile("/proc/sys/net/ipv4/tcp_congestion_control"); err == nil {
		sa.BBREnabled = strings.TrimSpace(string(b)) == "bbr"
	}
	if _, err := exec.LookPath("docker"); err == nil {
		sa.DockerPresent = true
	}
	if out, err := exec.CommandContext(ctx, "nft", "list", "ruleset").Output(); err == nil {
		sa.CVE202698432Protected = strings.Contains(string(out), "hdrlength != 5")
	}
	if err := exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "fail2ban").Run(); err == nil {
		sa.Fail2banActive = true
	}
	inspectSSH(ctx, &sa)

	fillHostResources(&sa)
	if !sa.BBREnabled {
		sa.Issues = append(sa.Issues, "TCP BBR congestion control is not active")
	}
	if !sa.CVE202698432Protected {
		sa.Issues = append(sa.Issues, "nftables CVE-2026-98432 ip hdrlength != 5 drop rule missing")
	}
	if sa.RAMTotalMB > 0 && sa.RAMTotalMB <= 1024 && sa.SwapTotalMB == 0 {
		sa.Issues = append(sa.Issues, "low-RAM host has no swap configured")
	}
	return sa
}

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

	// Add isolated CVE-2026-98432 input drop table without touching existing Docker chains.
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

	if ensureLowRAMSwap(ctx, log) {
		applied = append(applied, "swap:1G")
	}
	if ensureFail2ban(ctx, log) {
		applied = append(applied, "fail2ban:active")
	}
	return applied
}

func ensureLowRAMSwap(ctx context.Context, log *slog.Logger) bool {
	var sa agentv1.SystemAudit
	fillHostResources(&sa)
	if sa.RAMTotalMB == 0 || sa.RAMTotalMB > 1024 || sa.SwapTotalMB > 0 || sa.DiskFreeGB < 3.0 {
		return false
	}
	if _, err := os.Stat("/swapfile"); err == nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := exec.CommandContext(cctx, "fallocate", "-l", "1G", "/swapfile").Run(); err != nil {
		if ddErr := exec.CommandContext(cctx, "dd", "if=/dev/zero", "of=/swapfile", "bs=1M", "count=1024", "status=none").Run(); ddErr != nil {
			if log != nil {
				log.Warn("low-ram swapfile allocation skipped", "error", ddErr)
			}
			return false
		}
	}
	_ = os.Chmod("/swapfile", 0o600)
	if err := exec.CommandContext(cctx, "mkswap", "/swapfile").Run(); err != nil {
		_ = os.Remove("/swapfile")
		return false
	}
	if err := exec.CommandContext(cctx, "swapon", "/swapfile").Run(); err != nil {
		_ = os.Remove("/swapfile")
		return false
	}
	if fstab, err := os.ReadFile("/etc/fstab"); err == nil && !strings.Contains(string(fstab), "/swapfile") {
		if f, openErr := os.OpenFile("/etc/fstab", os.O_APPEND|os.O_WRONLY, 0o644); openErr == nil {
			_, _ = f.WriteString("\n/swapfile none swap sw 0 0\n")
			_ = f.Close()
		}
	}
	return true
}

func ensureFail2ban(ctx context.Context, log *slog.Logger) bool {
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "fail2ban").Run() == nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		switch {
		case hasBin("apt-get"):
			_ = exec.CommandContext(cctx, "apt-get", "update", "-qq").Run()
			icmd := exec.CommandContext(cctx, "apt-get", "install", "-y", "-qq", "fail2ban")
			icmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			if iErr := icmd.Run(); iErr != nil {
				if log != nil {
					log.Warn("fail2ban install skipped", "error", iErr)
				}
				return false
			}
		case hasBin("dnf"):
			if iErr := exec.CommandContext(cctx, "dnf", "install", "-y", "-q", "fail2ban").Run(); iErr != nil {
				return false
			}
		default:
			return false
		}
	}
	if err := exec.CommandContext(cctx, "systemctl", "enable", "--now", "fail2ban").Run(); err != nil {
		if log != nil {
			log.Warn("fail2ban start skipped", "error", err)
		}
		return false
	}
	return true
}

func hasBin(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// ComputeScore derives "optimal", "warning", or "critical" from system and instance findings.
func ComputeScore(rep *agentv1.AuditReport) string {
	for i := range rep.Instances {
		if len(rep.Instances[i].Errors) > 0 {
			return "critical"
		}
	}
	if len(rep.System.Issues) > 0 {
		return "warning"
	}
	for i := range rep.Instances {
		if len(rep.Instances[i].Warnings) > 0 {
			return "warning"
		}
	}
	return "optimal"
}

func fillHostResources(sa *agentv1.SystemAudit) {
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		ParseMemInfo(string(raw), sa)
	}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			sa.LoadAvg1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			if f, convErr := strconv.ParseFloat(fields[0], 64); convErr == nil {
				sa.UptimeSec = int64(f)
			}
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil && st.Blocks > 0 {
		total := float64(st.Blocks) * float64(st.Bsize)
		free := float64(st.Bavail) * float64(st.Bsize)
		const gb = 1024 * 1024 * 1024
		sa.DiskTotalGB = total / gb
		sa.DiskFreeGB = free / gb
		sa.DiskPercent = ((total - free) / total) * 100
	}
}

// ParseMemInfo parses /proc/meminfo text into RAM and swap MB metrics.
func ParseMemInfo(raw string, sa *agentv1.SystemAudit) {
	var totalKB, availKB, swapKB int64
	for line := range strings.SplitSeq(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			totalKB = v
		case "MemAvailable:":
			availKB = v
		case "SwapTotal:":
			swapKB = v
		}
	}
	if totalKB > 0 {
		sa.RAMTotalMB = totalKB / 1024
		usedKB := max(totalKB-availKB, 0)
		sa.RAMUsedMB = usedKB / 1024
		sa.RAMPercent = (float64(usedKB) / float64(totalKB)) * 100
	}
	sa.SwapTotalMB = swapKB / 1024
}
