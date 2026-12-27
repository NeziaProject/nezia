// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// ExecuteAgentOnlyBootstrap configures a host strictly as a pull-only remote agent.
func ExecuteAgentOnlyBootstrap(ctx context.Context, opts *BootstrapOptions, out io.Writer) error {
	p := NewPrinter(out)
	lang := detectDefaultLang(opts.Lang)
	cpURL := strings.TrimSpace(opts.CPURL)
	tok := strings.TrimSpace(opts.Token)
	if cpURL == "" || tok == "" {
		return errors.New("agent-only bootstrap requires --cp-url and --token")
	}
	agentEnv := RenderEnvFile([][2]string{
		{"NEZIA_ENDPOINT", cpURL},
		{"NEZIA_AGENT_TOKEN", tok},
	})
	agentUnit := RenderAgentUnit(&AgentUnitConfig{
		BinPath:     opts.BinPath,
		Subcommand:  "agent",
		EnvFile:     filepath.Join(opts.ConfigDir, "agent.env"),
		AllowDocker: opts.Engine == "docker" || opts.Lite,
		Remote:      true,
	})
	if opts.DryRun {
		p.Step("Dry-run agent-only mode: no OS changes made")
		_, _ = fmt.Fprintf(out, "\n--- agent.env ---\n%s\n--- nezia-agent.service ---\n%s", agentEnv, agentUnit)
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("bootstrap requires root privileges")
	}
	if err := os.MkdirAll(opts.ConfigDir, 0o750); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	if err := WriteFileAtomic(filepath.Join(opts.ConfigDir, "agent.env"), agentEnv, 0o600); err != nil {
		return err
	}
	if err := WriteFileAtomic("/etc/systemd/system/nezia-agent.service", agentUnit, 0o644); err != nil {
		return err
	}
	for _, cmd := range [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--now", "nezia-agent.service"},
	} {
		if outBytes, err := exec.CommandContext(ctx, cmd[0], cmd[1:]...).CombinedOutput(); err != nil { //nolint:gosec // fixed systemctl commands
			return fmt.Errorf("%s: %w (%s)", strings.Join(cmd, " "), err, strings.TrimSpace(string(outBytes)))
		}
	}
	p.OK("%s", trText(lang, "Агент nezia-agent установлен и подключён к "+cpURL, "nezia-agent installed and connected to "+cpURL))
	return nil
}

func resolveBootstrapI1(raw string, listenPort int) (string, error) {
	v := strings.TrimSpace(raw)
	low := strings.ToLower(v)
	switch low {
	case "none", "off":
		return "none", nil
	case "", "auto":
		preset := vpn.RecommendCPSPresetForPort(listenPort)
		res, err := vpn.GenerateCPS(string(preset), "")
		if err != nil {
			return "", err
		}
		return res.I1, nil
	case "quic", "dtls", "dns", "stun":
		res, err := vpn.GenerateCPS(low, "")
		if err != nil {
			return "", err
		}
		return res.I1, nil
	default:
		return vpn.ValidateI1Signature(v)
	}
}

func buildBootstrapAWGPlan(opts *BootstrapOptions, engine domain.DataplaneEngine) (*vpn.AWG31UpgradePlan, error) {
	port := opts.Port
	if port == 0 {
		port = vpn.RandomAWGPort(nil)
	}
	i1Val, err := resolveBootstrapI1(opts.I1, port)
	if err != nil {
		return nil, err
	}
	awgEngine := "kernel"
	if engine == domain.EngineUserspace {
		awgEngine = "userspace"
	}
	return vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
		Mode:                   "parallel",
		Engine:                 awgEngine,
		InterfaceName:          "awg0",
		ListenPort:             port,
		SubnetPrefix:           "10.8.1",
		I1:                     i1Val,
		UpgradeKernelAndReboot: opts.UpgradeKernel,
	})
}

func runLocalAWGSetup(ctx context.Context, plan *vpn.AWG31UpgradePlan, out io.Writer) (rebootNeeded bool, err error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, "bash", "-s")
	cmd.Stdin = strings.NewReader(plan.Script)
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "NEZIA_AGENT_SELF_EXEC=1")
	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) && exitErr.ExitCode() == vpn.AWGSetupRebootExitCode {
			return true, nil
		}
		return false, fmt.Errorf("local AWG 3.1+ setup failed: %w", runErr)
	}
	return false, nil
}

func queueDeferredAWGSetup(ctx context.Context, dataDir, nodeID string, plan *vpn.AWG31UpgradePlan) error {
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	gen, err := db.BumpNodeGeneration(ctx, nodeID)
	if err != nil {
		return err
	}
	spec := &fleet.AWGSetupSpec{
		RequestID:              uuid.NewString(),
		Mode:                   plan.Mode,
		Engine:                 plan.Engine,
		UpgradeKernelAndReboot: plan.UpgradeKernelAndReboot,
		InterfaceName:          plan.InterfaceName,
		ListenPort:             plan.ListenPort,
		SubnetPrefix:           plan.SubnetPrefix,
		Script:                 plan.Script,
		TargetGen:              gen,
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	return db.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   fleet.AWGSetupSettingKey(nodeID),
		Value: string(raw),
	})
}

func createInitialWebAdmin(ctx context.Context, dataDir, username, password string) error {
	if strings.TrimSpace(username) == "" || len(password) < 8 {
		return nil
	}
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if count, cErr := db.CountAdmins(ctx); cErr == nil && count > 0 {
		return nil
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	return db.CreateAdmin(ctx, &domain.AdminAccount{
		Username:     strings.TrimSpace(username),
		PasswordHash: hash,
	})
}
