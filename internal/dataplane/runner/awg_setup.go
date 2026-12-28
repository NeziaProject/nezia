// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	awgSetupTimeout        = 8 * time.Minute
	awgSetupRebootExitCode = 76
)

var errAWGSetupRebootRequired = errors.New("awg setup kernel upgraded, reboot required")

func defaultRebootHost(ctx context.Context) error {
	return exec.CommandContext(ctx, "systemctl", "reboot").Start()
}

func defaultSetupAWG(ctx context.Context, spec *agentv1.AWGSetupSpec) (string, error) {
	if spec == nil || strings.TrimSpace(spec.InterfaceName) == "" {
		return "", errors.New("empty AWG setup spec")
	}
	// C-01: synthesize the setup script locally from declarative fields rather than executing
	// arbitrary script bodies received over /agent/v1/desired-state.
	plan, err := vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
		Mode:                   spec.Mode,
		Engine:                 spec.Engine,
		InterfaceName:          spec.InterfaceName,
		ListenPort:             spec.ListenPort,
		SubnetPrefix:           spec.SubnetPrefix,
		I1:                     spec.I1,
		UpgradeKernelAndReboot: spec.UpgradeKernelAndReboot,
	})
	if err != nil {
		return "", fmt.Errorf("build local AWG 3.1+ plan: %w", err)
	}
	return runAWGSetupScript(ctx, plan.Script, spec)
}

func runAWGSetupScript(ctx context.Context, script string, spec *agentv1.AWGSetupSpec) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, awgSetupTimeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(os.Environ(),
		"DEBIAN_FRONTEND=noninteractive",
		"NEZIA_AGENT_SELF_EXEC=1",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == awgSetupRebootExitCode {
			return "awg-setup:kernel upgraded, rebooting to build DKMS", errAWGSetupRebootRequired
		}
		tail := trimErrorTail(out.String(), 600)
		if tail != "" {
			return "", fmt.Errorf("awg setup %s failed: %w (%s)", spec.InterfaceName, err, tail)
		}
		return "", fmt.Errorf("awg setup %s failed: %w", spec.InterfaceName, err)
	}
	engineLabel := spec.Engine
	if engineLabel == "" {
		engineLabel = "kernel"
	}
	return fmt.Sprintf("awg-setup:ready %s :%d/udp (AWG 3.1+ Mode A, %s)", spec.InterfaceName, spec.ListenPort, engineLabel), nil
}

func (r *Runner) executeSetupAWG(ctx context.Context, st *agentv1.DesiredState, rep *agentv1.Report) (string, error) {
	spec := st.SetupAWG
	if spec == nil || spec.RequestID == "" || spec.RequestID == r.lastSetupReqID || r.cfg.AWGSetup == nil {
		return "", nil
	}
	r.lastSetupReqID = spec.RequestID
	if r.log != nil {
		r.log.Info("starting pull-only AWG 3.1+ setup", "iface", spec.InterfaceName, "port", spec.ListenPort, "engine", spec.Engine, "req", spec.RequestID)
	}

	progressMsg := fmt.Sprintf("awg-setup:installing amneziawg-tools & DKMS on %s (2-4 min)", spec.InterfaceName)
	if spec.Engine == "userspace" {
		progressMsg = fmt.Sprintf("awg-setup:installing userspace amneziawg-go on %s (~30s, no reboot)", spec.InterfaceName)
	}
	_ = r.client.PostReport(ctx, &agentv1.Report{
		ReconciledGeneration: r.generation,
		Health:               agentv1.HealthHealthy,
		ProvisioningResults: []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         true,
			Detail:     progressMsg,
		}},
	})

	detail, err := r.cfg.AWGSetup(ctx, spec)
	if errors.Is(err, errAWGSetupRebootRequired) {
		rep.Health = agentv1.HealthHealthy
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         true,
			Detail:     "awg-setup:kernel upgraded, rebooting to build DKMS",
		}}
		return detail, errAWGSetupRebootRequired
	}
	if err != nil {
		rep.Health = agentv1.HealthError
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         false,
			Detail:     err.Error(),
		}}
		return "", err
	}

	// Re-register immediately so Control Plane discovers the newly created AWG 3.1+ interface
	// while preserving cp-ota capability and CPInstanceID locality proof.
	adopted := r.cfg.Discover(ctx)
	_, _ = r.client.Register(ctx, &agentv1.RegisterRequest{
		AgentVersion:   buildinfo.Version,
		SchemaVersions: []string{"1"},
		Capabilities:   r.cfg.Capabilities(),
		CPInstanceID:   r.cfg.CPInstanceID(),
		Adopted:        adopted,
	})
	return detail, nil
}

func (r *Runner) triggerHostReboot(ctx context.Context) {
	fn := r.cfg.OnReboot
	if fn == nil {
		fn = defaultRebootHost
	}
	if r.log != nil {
		r.log.Info("kernel upgraded for AWG DKMS, rebooting host")
	}
	if err := fn(ctx); err != nil && r.log != nil {
		r.log.Warn("host reboot trigger failed", "error", err)
	}
}

func trimErrorTail(raw string, maxChars int) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < 6; i-- {
		s := strings.TrimSpace(lines[i])
		if s != "" {
			kept = append([]string{s}, kept...)
		}
	}
	joined := strings.Join(kept, " | ")
	if len(joined) > maxChars {
		return joined[len(joined)-maxChars:]
	}
	return joined
}

func appendDetail(base, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return base
	}
	if strings.TrimSpace(base) == "" {
		return extra
	}
	return base + "; " + extra
}
