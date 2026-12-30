// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/dataplane/relay"
)

const (
	agentUnitPath      = "/etc/systemd/system/nezia-agent.service"
	agentOTADropInPath = "/etc/systemd/system/nezia-agent.service.d/nezia-ota.conf"
	agentOTADropInBody = "[Service]\nSuccessExitStatus=75 76\nRestartForceExitStatus=75 76\nProtectSystem=no\nProtectHome=no\nNoNewPrivileges=no\nCapabilityBoundingSet=\nCapabilityBoundingSet=~\nReadWritePaths=-/etc/nezia -/etc/nezia-agent -/etc/nftables.d -/var/lib/nezia-agent\n"
)

func defaultSelfUpdater(ctx context.Context, targetVersion string) (upgraded bool, detail string, err error) {
	return SelfUpdate(ctx, targetVersion, nil)
}

func defaultCPUpdater(ctx context.Context, targetVersion string) (upgraded, sameBinary bool, detail string, err error) {
	return SelfUpdateControlPlane(ctx, targetVersion, nil)
}

func defaultHardenSSH(ctx context.Context, spec *agentv1.SSHHardenSpec) (string, error) {
	return audit.ApplySSHHardening(ctx, spec, nil)
}

func (r *Runner) executeHardenSSH(ctx context.Context, st *agentv1.DesiredState, rep *agentv1.Report) (string, error) {
	spec := st.HardenSSH
	if spec == nil || spec.RequestID == "" || spec.RequestID == r.lastSSHReqID || r.cfg.HardenSSH == nil {
		return "", nil
	}
	r.lastSSHReqID = spec.RequestID
	if r.log != nil {
		r.log.Info("applying Zero-SSH OpenSSH hardening", "req", spec.RequestID, "disable_pw", spec.DisablePasswordAuth, "port", spec.SSHPort)
	}
	detail, err := r.cfg.HardenSSH(ctx, spec)
	if err != nil {
		rep.Health = agentv1.HealthError
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         false,
			Detail:     "ssh-harden: " + err.Error(),
		}}
		return "", err
	}
	return detail, nil
}

func (r *Runner) runPostApplyOps(
	ctx context.Context,
	st *agentv1.DesiredState,
	rep *agentv1.Report,
	detail string,
	prevGen int64,
) (needCPRestart, needRestart, needReboot bool, restartReason string) {
	if st.SetupAWG != nil {
		setupDetail, setupErr := r.executeSetupAWG(ctx, st, rep)
		if errors.Is(setupErr, errAWGSetupRebootRequired) {
			r.generation = prevGen
			rep.ReconciledGeneration = prevGen
			needReboot = true
		} else if setupErr == nil && setupDetail != "" {
			detail = appendDetail(detail, setupDetail)
		}
	}
	if st.HardenSSH != nil && len(rep.ProvisioningResults) == 0 {
		if sshDetail, sshErr := r.executeHardenSSH(ctx, st, rep); sshErr == nil && sshDetail != "" {
			detail = appendDetail(detail, sshDetail)
		}
	}
	if st.RebindCP != nil && len(rep.ProvisioningResults) == 0 {
		rebindDetail, rebindRestart, rebindErr := r.executeRebindCP(ctx, st, rep)
		if rebindErr == nil {
			if rebindDetail != "" {
				detail = appendDetail(detail, rebindDetail)
			}
			if rebindRestart {
				needRestart = true
				restartReason = "rebind_cp"
			}
		}
	}
	if len(rep.ProvisioningResults) == 0 && !needRestart {
		cpRestart, agentRestart, otaDetail := r.applyOTAUpdates(ctx, st, rep)
		needCPRestart = cpRestart
		needRestart = agentRestart
		if agentRestart {
			restartReason = "agent_ota"
		}
		if otaDetail != "" {
			detail = appendDetail(detail, otaDetail)
		}
	}
	if len(rep.ProvisioningResults) == 0 {
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation, OK: true, Detail: strings.TrimSpace(detail),
		}}
	}
	return needCPRestart, needRestart, needReboot, restartReason
}

func unitHasRequiredAgentDirectives(unitStr string) bool {
	return strings.Contains(unitStr, "ProtectSystem=no") &&
		strings.Contains(unitStr, "CapabilityBoundingSet=~") &&
		strings.Contains(unitStr, "ReadWritePaths=") &&
		strings.Contains(unitStr, "SuccessExitStatus=75") &&
		strings.Contains(unitStr, "RestartForceExitStatus=75")
}

// ensureAgentUnitDropIn refreshes the systemd override drop-in on legacy agent installs
// so future OTA updates, swapfile setup, fail2ban install, and SSH key checks work seamlessly.
// Returns true only when the drop-in was updated and `systemctl daemon-reload` succeeded.
func ensureAgentUnitDropIn(ctx context.Context) bool {
	unitRaw, err := os.ReadFile(agentUnitPath)
	if err != nil {
		return false
	}
	if unitHasRequiredAgentDirectives(string(unitRaw)) {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(agentOTADropInPath), 0o750); err != nil {
		return false
	}
	if cur, err := os.ReadFile(agentOTADropInPath); err == nil && string(cur) == agentOTADropInBody {
		return false
	}
	if err := os.WriteFile(agentOTADropInPath, []byte(agentOTADropInBody), 0o644); err != nil {
		return false
	}
	return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run() == nil
}

// cleanupLegacyAgentDuplicate removes a stale /usr/local/bin/nezia-agent copy after OTA
// upgrades /usr/bin/nezia-agent so PATH lookups never hit an older binary (P2-6).
func cleanupLegacyAgentDuplicate(targetPath string) {
	if filepath.Clean(targetPath) != "/usr/bin/nezia-agent" {
		return
	}
	const dup = "/usr/local/bin/nezia-agent"
	info, err := os.Lstat(dup)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	_ = os.Remove(dup)
}

func instanceAuditName(a *agentv1.AdoptedInstance) string {
	if a.Engine == "docker" || (a.Container != "" && a.Container != "host") {
		return a.Container
	}
	if iface := awg.IfaceName(a.ConfigPath); iface != "" {
		return iface
	}
	if a.Protocol != "" {
		return a.Protocol
	}
	return "host"
}

func defaultCollectAudit(ctx context.Context) *agentv1.AuditReport {
	sys := audit.InspectSystem(ctx)
	adopted := driver.DiscoverAdopted(ctx)
	insts := make([]agentv1.VPNInstanceAudit, 0, len(adopted))
	nowUnix := time.Now().Unix()
	for i := range adopted {
		a := &adopted[i]
		iface := awg.IfaceName(a.ConfigPath)
		ia := agentv1.VPNInstanceAudit{
			Name:       instanceAuditName(a),
			Runtime:    a.Engine,
			ListenPort: a.ListenPort,
			PeersCount: len(a.Peers),
		}
		if a.Protocol == "xray" {
			ia.Protocol = "xray"
		} else {
			ia.Protocol = audit.DetectAWGMode(a.Interface)
			ia.Errors, ia.Warnings = audit.LintAWGInterface(a.Interface)
			if a.Engine != "docker" {
				ia.Warnings = append(ia.Warnings, audit.CheckPeerRoutedCIDRs(ctx, iface, a.Interface, a.Peers)...)
			}
			if samples, err := awg.CollectTraffic(ctx, driver.NewTarget(a.Container, ""), a.Tool, iface); err == nil {
				for _, s := range samples {
					ia.RXBytes += s.RX
					ia.TXBytes += s.TX
					if s.LastHandshake > ia.LastHandshake {
						ia.LastHandshake = s.LastHandshake
					}
					if s.LastHandshake > 0 && nowUnix-s.LastHandshake >= 0 && nowUnix-s.LastHandshake <= 180 {
						ia.OnlinePeers++
					}
				}
			}
		}
		insts = append(insts, ia)
	}
	rep := &agentv1.AuditReport{System: sys, Instances: insts}
	rep.Score = audit.ComputeScore(rep)
	return rep
}

func defaultCollectStats(ctx context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) {
	adopted := driver.DiscoverAdopted(ctx)
	var samples []agentv1.TrafficSample
	for i := range adopted {
		a := &adopted[i]
		if a.Protocol != "awg" {
			continue
		}
		target := driver.NewTarget(a.Container, "")
		iface := awg.IfaceName(a.ConfigPath)
		if s, err := awg.CollectTraffic(ctx, target, a.Tool, iface); err == nil {
			samples = append(samples, s...)
		}
	}
	return samples, relay.CollectStats(ctx)
}
