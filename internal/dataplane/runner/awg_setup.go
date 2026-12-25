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
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const awgSetupTimeout = 8 * time.Minute

func defaultSetupAWG(ctx context.Context, spec *agentv1.AWGSetupSpec) (string, error) {
	if spec == nil || strings.TrimSpace(spec.Script) == "" {
		return "", errors.New("empty AWG setup script")
	}
	if !strings.HasPrefix(spec.Script, "#!/usr/bin/env bash\n") {
		return "", errors.New("invalid AWG setup script header")
	}
	cctx, cancel := context.WithTimeout(ctx, awgSetupTimeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, "bash", "-s")
	cmd.Stdin = strings.NewReader(spec.Script)
	cmd.Env = append(os.Environ(),
		"DEBIAN_FRONTEND=noninteractive",
		"NEZIA_AGENT_SELF_EXEC=1",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		tail := trimErrorTail(out.String(), 600)
		if tail != "" {
			return "", fmt.Errorf("awg setup %s failed: %w (%s)", spec.InterfaceName, err, tail)
		}
		return "", fmt.Errorf("awg setup %s failed: %w", spec.InterfaceName, err)
	}
	return fmt.Sprintf("awg-setup:ready %s :%d/udp (AWG 3.1+ Mode A)", spec.InterfaceName, spec.ListenPort), nil
}

func (r *Runner) executeSetupAWG(ctx context.Context, st *agentv1.DesiredState, rep *agentv1.Report) (string, error) {
	spec := st.SetupAWG
	if spec == nil || spec.RequestID == "" || spec.RequestID == r.lastSetupReqID || r.cfg.AWGSetup == nil {
		return "", nil
	}
	r.lastSetupReqID = spec.RequestID
	if r.log != nil {
		r.log.Info("starting pull-only AWG 3.1+ setup", "iface", spec.InterfaceName, "port", spec.ListenPort, "req", spec.RequestID)
	}

	// Report progress immediately so WebUI shows active installation while DKMS builds.
	_ = r.client.PostReport(ctx, &agentv1.Report{
		ReconciledGeneration: r.generation,
		Health:               agentv1.HealthHealthy,
		ProvisioningResults: []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         true,
			Detail:     fmt.Sprintf("awg-setup:installing amneziawg-tools & DKMS on %s (2-4 min)", spec.InterfaceName),
		}},
	})

	detail, err := r.cfg.AWGSetup(ctx, spec)
	if err != nil {
		rep.Health = agentv1.HealthError
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         false,
			Detail:     err.Error(),
		}}
		return "", err
	}

	// Re-register immediately so Control Plane discovers the newly created AWG 3.1+ interface.
	adopted := r.cfg.Discover(ctx)
	_, _ = r.client.Register(ctx, &agentv1.RegisterRequest{
		AgentVersion:   buildinfo.Version,
		SchemaVersions: []string{"1"},
		Capabilities:   agentCapabilities,
		Adopted:        adopted,
	})
	return detail, nil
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
