// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	cpUnitPath               = "/etc/systemd/system/nezia.service"
	cpBinaryPath             = "/usr/local/bin/nezia"
	cpInstanceIDPath         = "/run/nezia/cp.id"
	cpInstanceIDFallbackPath = "/var/lib/nezia/cp.id"
)

var reNeziaVersion = regexp.MustCompile(`\b(\d+\.\d+\.\d+(?:-[A-Za-z0-9.]+)?)\b`)

// detectControlPlaneBinary returns the Control Plane `nezia` binary path when
// this host runs `nezia.service` locally, enabling 1-click Control Plane OTA.
func detectControlPlaneBinary() string {
	if _, err := os.Stat(cpUnitPath); err != nil {
		return ""
	}
	if raw, err := os.ReadFile(cpUnitPath); err == nil {
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if after, ok := strings.CutPrefix(line, "ExecStart="); ok {
				fields := strings.Fields(after)
				if len(fields) > 0 && filepath.Base(fields[0]) == "nezia" {
					if _, sErr := os.Stat(fields[0]); sErr == nil {
						return fields[0]
					}
				}
			}
		}
	}
	if _, err := os.Stat(cpBinaryPath); err == nil {
		return cpBinaryPath
	}
	return ""
}

func defaultCPInstanceID() string {
	for _, p := range []string{cpInstanceIDPath, cpInstanceIDFallbackPath} {
		if raw, err := os.ReadFile(p); err == nil { //nolint:gosec // fixed local runtime identity paths
			if s := strings.TrimSpace(string(raw)); s != "" {
				return s
			}
		}
	}
	return ""
}

func defaultCapabilities() []string {
	caps := make([]string, len(agentCapabilities), len(agentCapabilities)+1)
	copy(caps, agentCapabilities)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if detectControlPlaneBinary() != "" && defaultCPInstanceID() != "" &&
		exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "nezia.service").Run() == nil {
		caps = append(caps, "cp-ota")
	}
	return caps
}

// SelfUpdateControlPlane downloads, SHA-256 verifies, self-checks, and atomically
// replaces the local `nezia` Control Plane binary.
func SelfUpdateControlPlane(ctx context.Context, targetVersion string, cfg *SelfUpdateConfig) (upgraded, sameBinary bool, detail string, err error) {
	var c SelfUpdateConfig
	if cfg != nil {
		c = *cfg
	}
	if strings.TrimSpace(c.TargetPath) == "" {
		c.TargetPath = detectControlPlaneBinary()
	}
	if strings.TrimSpace(c.TargetPath) == "" {
		return false, false, "", errors.New("local Control Plane binary (nezia.service) not found")
	}
	c.BinaryName = "nezia"

	if strings.TrimSpace(c.CurrentVersion) == "" {
		c.CurrentVersion = probeBinaryVersion(ctx, c.TargetPath)
	}
	tag := normalizeTag(targetVersion)
	if c.CurrentVersion != "" && c.CurrentVersion != "dev" && vpn.CompareSemVer(c.CurrentVersion, tag) >= 0 {
		return false, false, "", nil
	}

	// Resolve running executable BEFORE SelfUpdate replaces targetPath (otherwise Linux
	// /proc/self/exe returns "... (deleted)" and sameBinary is always false, H-03).
	if exe, eErr := os.Executable(); eErr == nil {
		if resolved, sErr := filepath.EvalSymlinks(exe); sErr == nil {
			exe = resolved
		}
		targetResolved := c.TargetPath
		if resolved, sErr := filepath.EvalSymlinks(c.TargetPath); sErr == nil {
			targetResolved = resolved
		}
		sameBinary = exe == targetResolved
	}

	ok, d, uErr := SelfUpdate(ctx, tag, &c)
	if uErr != nil || !ok {
		return ok, false, d, uErr
	}
	return true, sameBinary, "cp:nezia->" + tag, nil
}

func probeBinaryVersion(ctx context.Context, binPath string) string {
	out, err := exec.CommandContext(ctx, binPath, "version").CombinedOutput() //nolint:gosec // local installed nezia binary
	if err != nil {
		return ""
	}
	if m := reNeziaVersion.FindStringSubmatch(string(out)); len(m) == 2 {
		return "v" + m[1]
	}
	return ""
}

func defaultRestartControlPlane(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "systemctl", "restart", "nezia.service").Run()
}

func (r *Runner) applyOTAUpdates(ctx context.Context, st *agentv1.DesiredState, rep *agentv1.Report) (needCPRestart, needAgentRestart bool, detail string) {
	if st.TargetControlPlaneVersion != "" && r.cfg.CPUpdater != nil {
		upgraded, sameBin, cpDetail, cpErr := r.cfg.CPUpdater(ctx, st.TargetControlPlaneVersion)
		if cpErr != nil {
			if r.log != nil {
				r.log.Error("control plane self-update failed", "target", st.TargetControlPlaneVersion, "error", cpErr)
			}
			rep.Health = agentv1.HealthError
			rep.ProvisioningResults = []agentv1.ProvisioningResult{{
				Generation: st.Generation, OK: false, Detail: "cp self-update: " + cpErr.Error(),
			}}
			return false, false, ""
		}
		if upgraded {
			needCPRestart = true
			if sameBin {
				needAgentRestart = true
			}
			detail = appendDetail(detail, cpDetail)
		}
	}
	if st.TargetAgentVersion != "" && r.cfg.SelfUpdater != nil && !needAgentRestart {
		upgraded, upgDetail, upgErr := r.cfg.SelfUpdater(ctx, st.TargetAgentVersion)
		if upgErr != nil {
			if r.log != nil {
				r.log.Error("agent self-update failed", "target", st.TargetAgentVersion, "error", upgErr)
			}
			rep.Health = agentv1.HealthError
			rep.ProvisioningResults = []agentv1.ProvisioningResult{{
				Generation: st.Generation, OK: false, Detail: "agent self-update: " + upgErr.Error(),
			}}
			return needCPRestart, false, detail
		}
		if upgraded {
			needAgentRestart = true
			detail = appendDetail(detail, upgDetail)
		}
	}
	return needCPRestart, needAgentRestart, detail
}
