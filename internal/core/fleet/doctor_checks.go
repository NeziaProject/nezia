// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func checkNodeHeartbeat(n *domain.Node, cpVersion string, now time.Time) DoctorCheck {
	if n.Status == domain.NodeStatusOffline || n.LastSeenAt == nil {
		return DoctorCheck{
			Stage: "heartbeat", Status: DoctorFail, Title: "Agent Heartbeat & Version",
			Detail: "node is offline or has never reported",
			Hint:   "Check nezia-agent.service and mTLS :8443 connectivity",
		}
	}
	age := now.Sub(n.LastSeenAt.UTC())
	if age > 3*time.Minute {
		return DoctorCheck{
			Stage: "heartbeat", Status: DoctorFail, Title: "Agent Heartbeat & Version",
			Detail: fmt.Sprintf("last heartbeat %s ago (> 3m)", age.Round(time.Second)),
			Hint:   "Inspect journalctl -u nezia-agent on this node",
		}
	}
	if n.ReportedGeneration < n.DesiredGeneration {
		return DoctorCheck{
			Stage: "heartbeat", Status: DoctorWarn, Title: "Agent Heartbeat & Version",
			Detail: fmt.Sprintf("reconcile pending (%d/%d), agent=%s", n.ReportedGeneration, n.DesiredGeneration, n.AgentVersion),
			Hint:   "Wait for the next poll cycle or check reconcile logs",
		}
	}
	if cpVersion != "" && cpVersion != "dev" && n.AgentVersion != "" && strings.TrimPrefix(n.AgentVersion, "v") != strings.TrimPrefix(cpVersion, "v") {
		return DoctorCheck{
			Stage: "heartbeat", Status: DoctorWarn, Title: "Agent Heartbeat & Version",
			Detail: fmt.Sprintf("agent %s lags behind CP %s (heartbeat %s ago)", n.AgentVersion, cpVersion, age.Round(time.Second)),
			Hint:   "Run 1-Click Agent OTA in Settings -> Updates",
		}
	}
	return DoctorCheck{
		Stage: "heartbeat", Status: DoctorPass, Title: "Agent Heartbeat & Version",
		Detail: fmt.Sprintf("online (%s ago), synced rev %d, agent %s", age.Round(time.Second), n.ReportedGeneration, n.AgentVersion),
	}
}

func checkNodeFirewall(hasAudit bool, aud *nodeAuditSnapshot) DoctorCheck {
	if !hasAudit {
		return DoctorCheck{Stage: "firewall", Status: DoctorWarn, Title: "Firewall & Isolation", Detail: "no audit report received yet"}
	}
	if len(aud.System.CriticalIssues) > 0 {
		return DoctorCheck{
			Stage: "firewall", Status: DoctorFail, Title: "Firewall & Isolation",
			Detail: strings.Join(aud.System.CriticalIssues, "; "),
			Hint:   "Enable nezia_mtls allowlist or apply D-47 hardening immediately",
		}
	}
	var fwIssues []string
	if !aud.System.CVE202698432Protected {
		fwIssues = append(fwIssues, "CVE-2026-98432 ip hdrlength!=5 rule missing")
	}
	for _, iss := range aud.System.Issues {
		low := strings.ToLower(iss)
		if strings.Contains(low, "nftables") || strings.Contains(low, "mesh") || strings.Contains(low, "firewall") {
			fwIssues = append(fwIssues, iss)
		}
	}
	if len(fwIssues) > 0 {
		return DoctorCheck{
			Stage: "firewall", Status: DoctorWarn, Title: "Firewall & Isolation",
			Detail: strings.Join(fwIssues, "; "),
			Hint:   "Click Apply D-47 Hardening on this node",
		}
	}
	return DoctorCheck{Stage: "firewall", Status: DoctorPass, Title: "Firewall & Isolation", Detail: "CVE-2026-98432 & nftables isolation verified"}
}

func checkNodeTunnels(peers []domain.Peer, hasAudit bool, aud *nodeAuditSnapshot) DoctorCheck {
	var instErrs, instWarns []string
	if hasAudit {
		for _, inst := range aud.Instances {
			instErrs = append(instErrs, inst.Errors...)
			instWarns = append(instWarns, inst.Warnings...)
		}
	}
	if len(instErrs) > 0 {
		return DoctorCheck{
			Stage: "tunnels", Status: DoctorFail, Title: "Tunnels & Routes",
			Detail: strings.Join(instErrs, "; "),
			Hint:   "Migrate legacy AWG < 3.1 interfaces to AWG 3.1+ Mode A",
		}
	}
	var oneWay []string
	for i := range peers {
		p := &peers[i]
		if p.Status == domain.PeerStatusActive && p.TrafficTx > 0 && p.TrafficRx == 0 {
			oneWay = append(oneWay, p.Name)
		}
	}
	if len(instWarns) > 0 || len(oneWay) > 0 {
		parts := append([]string(nil), instWarns...)
		if len(oneWay) > 0 {
			parts = append(parts, "one-way peers (TX>0, RX=0): "+strings.Join(oneWay, ", "))
		}
		return DoctorCheck{
			Stage: "tunnels", Status: DoctorWarn, Title: "Tunnels & Routes",
			Detail: strings.Join(parts, "; "),
			Hint:   "Re-sync node (routed_cidrs) or verify UDP port / Stealth ACL / CPS I1",
		}
	}
	return DoctorCheck{
		Stage: "tunnels", Status: DoctorPass, Title: "Tunnels & Routes",
		Detail: fmt.Sprintf("%d peer(s) checked, 0 protocol errors or route drifts", len(peers)),
	}
}

func checkNodeUplinks(pol *UplinksPolicy, rep *UplinksReport) DoctorCheck {
	if pol == nil || !pol.Enabled || len(pol.Uplinks) == 0 {
		return DoctorCheck{Stage: "uplinks", Status: DoctorSkip, Title: "Multi-Exit Uplinks", Detail: "not configured on this node"}
	}
	if rep == nil {
		return DoctorCheck{Stage: "uplinks", Status: DoctorWarn, Title: "Multi-Exit Uplinks", Detail: "awaiting first watchdog report from agent"}
	}
	if rep.KillSwitchActive || rep.ActiveUplink == "" {
		return DoctorCheck{
			Stage: "uplinks", Status: DoctorFail, Title: "Multi-Exit Uplinks",
			Detail: "all uplinks down — table 100 blackhole kill-switch active",
			Hint:   "Check Exit node reachability, Stealth ACL, and uplink keys",
		}
	}
	upCount, activeRTT := 0, 0
	var errs []string
	for _, u := range rep.Uplinks {
		if u.State == "up" {
			upCount++
		}
		if u.Active {
			activeRTT = u.RTTMs
		}
		if u.LastError != "" {
			errs = append(errs, u.Name+": "+u.LastError)
		}
	}
	if len(errs) > 0 || upCount < len(pol.Uplinks) {
		return DoctorCheck{
			Stage: "uplinks", Status: DoctorWarn, Title: "Multi-Exit Uplinks",
			Detail: fmt.Sprintf("active=%s (%dms), %d/%d up%s", rep.ActiveUplink, activeRTT, upCount, len(pol.Uplinks), suffixIf(errs)),
			Hint:   "Inspect degraded backup uplink on the node page",
		}
	}
	return DoctorCheck{
		Stage: "uplinks", Status: DoctorPass, Title: "Multi-Exit Uplinks",
		Detail: fmt.Sprintf("active=%s (%dms), %d/%d uplinks healthy, mode=%s", rep.ActiveUplink, activeRTT, upCount, len(pol.Uplinks), rep.Mode),
	}
}

func checkNodeSmartEntry(pol *SmartEntryPolicy, st *SmartEntryStatus) DoctorCheck {
	if pol == nil || !pol.Enabled {
		return DoctorCheck{Stage: "smart_entry", Status: DoctorSkip, Title: "Mode B Smart Entry", Detail: "disabled on this node"}
	}
	if st == nil {
		return DoctorCheck{Stage: "smart_entry", Status: DoctorWarn, Title: "Mode B Smart Entry", Detail: "awaiting first Smart Entry telemetry report"}
	}
	if !st.DNSRunning || !st.BrainNFTActive {
		return DoctorCheck{
			Stage: "smart_entry", Status: DoctorFail, Title: "Mode B Smart Entry",
			Detail: fmt.Sprintf("dns_running=%v brain_nft_active=%v", st.DNSRunning, st.BrainNFTActive),
			Hint:   "Trigger Smart Entry Sync or inspect nezia doctor on the entry node",
		}
	}
	if st.LastSyncError != "" {
		return DoctorCheck{
			Stage: "smart_entry", Status: DoctorWarn, Title: "Mode B Smart Entry",
			Detail: fmt.Sprintf("DNS active (%d domains, %d live @vpn_dst), sync warn: %s", st.VPNDomains, st.VPNDstLiveCount, st.LastSyncError),
			Hint:   "Re-run Smart Entry ULM sync once upstream mirrors are reachable",
		}
	}
	return DoctorCheck{
		Stage: "smart_entry", Status: DoctorPass, Title: "Mode B Smart Entry",
		Detail: fmt.Sprintf("Go DNS %s active (%.0f%% cache hit), %d VPN domains, %d live @vpn_dst", st.DNSListenAddr, st.CacheHitPct, st.VPNDomains, st.VPNDstLiveCount),
	}
}

func checkNodeBaseline(hasAudit bool, aud *nodeAuditSnapshot) DoctorCheck {
	if !hasAudit {
		return DoctorCheck{Stage: "baseline", Status: DoctorWarn, Title: "Host Baseline (D-47)", Detail: "awaiting system telemetry"}
	}
	var warns []string
	if !aud.System.BBREnabled {
		warns = append(warns, "BBR off")
	}
	if !aud.System.SSHPasswordAuthOff {
		warns = append(warns, "SSH password auth enabled")
	}
	if !aud.System.Fail2banActive {
		warns = append(warns, "Fail2Ban inactive")
	}
	if aud.System.RAMTotalMB > 0 && aud.System.RAMTotalMB <= 1024 && aud.System.SwapTotalMB == 0 {
		warns = append(warns, "no swap on <=1GB host")
	}
	if aud.System.DiskPercent >= 90 {
		warns = append(warns, fmt.Sprintf("disk %.0f%% full", aud.System.DiskPercent))
	}
	if aud.System.RAMPercent >= 90 {
		warns = append(warns, fmt.Sprintf("RAM %.0f%% used", aud.System.RAMPercent))
	}
	if aud.System.AgentUnitLegacy {
		warns = append(warns, "legacy systemd unit missing SuccessExitStatus=75 76")
	}
	if len(warns) > 0 {
		hint := "Run D-47 Hardening and Zero-SSH OpenSSH Hardening"
		if aud.System.AgentUnitLegacy {
			const unitHint = "Refresh legacy nezia-agent.service drop-in once via SSH (see docs/how-to/deployment.md) and run systemctl daemon-reload && systemctl restart nezia-agent"
			if len(warns) == 1 {
				hint = unitHint
			} else {
				hint += "; " + unitHint
			}
		}
		return DoctorCheck{
			Stage: "baseline", Status: DoctorWarn, Title: "Host Baseline (D-47)",
			Detail: strings.Join(warns, ", "),
			Hint:   hint,
		}
	}
	return DoctorCheck{
		Stage: "baseline", Status: DoctorPass, Title: "Host Baseline (D-47)",
		Detail: fmt.Sprintf("BBR + Fail2Ban + SSH keys OK (RAM %.0f%%, Disk %.0f%%)", aud.System.RAMPercent, aud.System.DiskPercent),
	}
}

func suffixIf(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return " (" + strings.Join(items, "; ") + ")"
}
