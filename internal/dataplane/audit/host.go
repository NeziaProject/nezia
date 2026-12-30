// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// InspectSystem collects D-47 host security posture and live CPU/RAM/Disk/Uptime telemetry.
func InspectSystem(ctx context.Context) agentv1.SystemAudit {
	sa := agentv1.SystemAudit{DpkgClean: true}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		sa.KernelVersion = strings.TrimSpace(string(b))
		sa.RunningKernel = sa.KernelVersion
	}
	inspectKernelHeaders(ctx, &sa)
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
	var nftRuleset string
	if out, err := exec.CommandContext(ctx, "nft", "list", "ruleset").Output(); err == nil {
		nftRuleset = string(out)
		sa.CVE202698432Protected = strings.Contains(nftRuleset, "hdrlength != 5")
	}
	if err := exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "fail2ban").Run(); err == nil {
		sa.Fail2banActive = true
	}
	inspectSSH(ctx, &sa)
	inspectHostNetworkSecurity(nftRuleset, &sa)
	inspectAgentUnit(&sa)

	fillHostResources(&sa)
	if !sa.BBREnabled {
		sa.Issues = append(sa.Issues, "TCP BBR congestion control is not active")
	}
	if !sa.CVE202698432Protected {
		sa.Issues = append(sa.Issues, "nftables CVE-2026-98432 ip hdrlength != 5 drop rule missing")
	}
	if !sa.SSHPasswordAuthOff {
		sa.Issues = append(sa.Issues, "SSH password authentication is enabled (run Zero-SSH hardening to enforce key-only login)")
	}
	if sa.RAMTotalMB > 0 && sa.RAMTotalMB <= 1024 && sa.SwapTotalMB == 0 {
		sa.Issues = append(sa.Issues, "low-RAM host has no swap configured")
	}
	return sa
}

// ComputeScore derives "optimal", "warning", or "critical" from system and instance findings.
func ComputeScore(rep *agentv1.AuditReport) string {
	if len(rep.System.CriticalIssues) > 0 {
		return "critical"
	}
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
	sa.CPUPercent = sampleCPUPercent(sa.LoadAvg1)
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

func inspectKernelHeaders(ctx context.Context, sa *agentv1.SystemAudit) {
	kver := strings.TrimSpace(sa.KernelVersion)
	if kver == "" {
		return
	}
	if _, err := os.Stat("/lib/modules/" + kver + "/build"); err == nil {
		sa.KernelHeadersAvailable = new(true)
		return
	}
	if _, err := exec.LookPath("apt-cache"); err != nil {
		return
	}
	if exec.CommandContext(ctx, "apt-cache", "show", "linux-headers-"+kver).Run() == nil {
		sa.KernelHeadersAvailable = new(true)
		return
	}
	sa.KernelHeadersAvailable = new(false)

	arch := "amd64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	if out, err := exec.CommandContext(ctx, "apt-cache", "policy", "linux-image-"+arch).Output(); err == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if rest, ok := strings.CutPrefix(trimmed, "Candidate:"); ok {
				cand := strings.TrimSpace(rest)
				if cand != "" && cand != "(none)" {
					sa.CandidateKernel = cand
				}
				break
			}
		}
	}
}

func inspectAgentUnit(sa *agentv1.SystemAudit) {
	unitRaw, err := os.ReadFile("/etc/systemd/system/nezia-agent.service")
	if err != nil {
		return
	}
	dropInRaw, _ := os.ReadFile("/etc/systemd/system/nezia-agent.service.d/nezia-ota.conf")
	sa.AgentUnitLegacy = IsLegacyAgentUnit(string(unitRaw), string(dropInRaw))
}

// IsLegacyAgentUnit reports whether a host's nezia-agent.service (plus optional
// nezia-ota.conf drop-in) lacks v1.12.1+ OTA exit-status directives or keeps
// ProtectSystem=full/strict active without an override (N-11).
func IsLegacyAgentUnit(unitBody, dropInBody string) bool {
	if strings.TrimSpace(unitBody) == "" {
		return false
	}
	combined := unitBody + "\n" + dropInBody
	if !strings.Contains(combined, "SuccessExitStatus=75") ||
		!strings.Contains(combined, "RestartForceExitStatus=75") {
		return true
	}
	hasStrictUnit := strings.Contains(unitBody, "ProtectSystem=full") || strings.Contains(unitBody, "ProtectSystem=strict")
	return hasStrictUnit && !strings.Contains(dropInBody, "ProtectSystem=no")
}
