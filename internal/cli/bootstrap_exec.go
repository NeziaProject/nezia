// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
)

// ExecuteBootstrap performs discovery, optional AWG setup, state seeding, privilege separation, and systemd install.
func ExecuteBootstrap(ctx context.Context, opts *BootstrapOptions, out io.Writer) error {
	if opts.AgentOnly {
		return ExecuteAgentOnlyBootstrap(ctx, opts, out)
	}
	p := NewPrinter(out)
	lang := detectDefaultLang(opts.Lang)
	probe := ProbeLocalHost(ctx)

	modeLabel := "Core Greenfield"
	if opts.Lite {
		modeLabel = "Nezia Lite (Safe-Merge Adopt)"
	} else if opts.SafeMerge {
		modeLabel = "Host Safe-Merge"
	}
	p.Banner("Bootstrap — "+modeLabel, buildinfo.Summary("nezia"))

	role := parseBootstrapRole(opts.Role)
	engine := parseBootstrapEngine(ctx, opts.Engine, opts.Lite)
	adopted := driver.DiscoverAdopted(ctx)
	safeMerge := opts.Lite || opts.SafeMerge || len(adopted) > 0
	p.OK("Role=%s Engine=%s (existing=%d, safe_merge=%v)", role, engine, len(adopted), safeMerge)

	var awgPlan *vpn.AWG31UpgradePlan
	if opts.SetupAWG && role != domain.NodeRoleRelay && engine != domain.EngineDocker {
		var planErr error
		awgPlan, planErr = buildBootstrapAWGPlan(opts, engine)
		if planErr != nil {
			return planErr
		}
	}
	nodeName := resolveNodeName(opts.NodeName)
	vpnAddr := resolveBootstrapVPNAddr(opts.VPNAddr, awgPlan, probe)
	endpoint := resolveBootstrapEndpoint(opts.Endpoint, awgPlan, probe)

	serveEnv := RenderEnvFile([][2]string{
		{"NEZIA_DATA_DIR", opts.DataDir},
		{"NEZIA_LOOPBACK_ADDR", defaultLoopback},
		{"NEZIA_AGENT_SOCK", defaultUnixSock},
		{"NEZIA_VPN_ADDR", vpnAddr},
		{"NEZIA_DOMAIN", strings.TrimSpace(opts.Domain)},
	})
	serveUnit := RenderServeUnit(&ServeUnitConfig{
		BinPath:        opts.BinPath,
		DataDir:        opts.DataDir,
		EnvFile:        filepath.Join(opts.ConfigDir, "serve.env"),
		NeedBindLowTCP: opts.Domain != "" || strings.HasSuffix(vpnAddr, ":443"),
	})
	agentUnit := RenderAgentUnit(&AgentUnitConfig{
		BinPath:     opts.BinPath,
		Subcommand:  "agent",
		EnvFile:     filepath.Join(opts.ConfigDir, "agent.env"),
		AllowDocker: engine == domain.EngineDocker || safeMerge,
	})

	if opts.DryRun {
		p.Step("Dry-run mode: no OS changes made")
		p.KV("Node Name", nodeName)
		p.KV("Role / Engine", fmt.Sprintf("%s / %s", role, engine))
		p.KV("serve.env", strings.TrimSpace(serveEnv))
		_, _ = fmt.Fprintf(out, "\n--- nezia.service ---\n%s\n--- nezia-agent.service ---\n%s", serveUnit, agentUnit)
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("bootstrap requires root privileges (use sudo)")
	}

	var (
		rebootQueued bool
		err          error
	)
	if awgPlan != nil {
		p.Step("%s", trText(lang, "Разворачиваем AmneziaWG 3.1+ ("+awgPlan.Engine+")...", "Deploying AmneziaWG 3.1+ ("+awgPlan.Engine+")..."))
		rebootQueued, err = runLocalAWGSetup(ctx, awgPlan, out)
		if err != nil {
			return err
		}
	}

	return finalizeBootstrapHost(ctx, opts, probe, p, nodeName, endpoint, vpnAddr, role, engine, safeMerge, serveEnv, serveUnit, agentUnit, awgPlan, rebootQueued, out)
}

func finalizeBootstrapHost(
	ctx context.Context,
	opts *BootstrapOptions,
	probe *LocalProbe,
	p *Printer,
	nodeName, endpoint, vpnAddr string,
	role domain.NodeRole,
	engine domain.DataplaneEngine,
	safeMerge bool,
	serveEnv, serveUnit, agentUnit string,
	awgPlan *vpn.AWG31UpgradePlan,
	rebootQueued bool,
	out io.Writer,
) error {
	uid, gid, err := ensureNeziaUser(ctx)
	if err != nil {
		return err
	}
	for _, dir := range []string{opts.DataDir, opts.ConfigDir} {
		if mkErr := os.MkdirAll(dir, 0o750); mkErr != nil {
			return fmt.Errorf("mkdir %s: %w", dir, mkErr)
		}
	}

	hardenProfile := ""
	if opts.Harden {
		hardenProfile = "enforce-d47"
		if engine == domain.EngineDocker || safeMerge {
			hardenProfile = "docker-safe"
		}
	}
	nodeID, agentTok, setupTok, err := seedLocalState(ctx, opts.DataDir, nodeName, endpoint, role, engine, safeMerge, hardenProfile)
	if err != nil {
		return err
	}
	adminCreated := false
	if strings.TrimSpace(opts.AdminUser) != "" && len(opts.AdminPass) >= 8 {
		if aErr := createInitialWebAdmin(ctx, opts.DataDir, opts.AdminUser, opts.AdminPass); aErr == nil {
			adminCreated = true
		}
	}
	var peerInfo *day1PeerInfo
	if awgPlan != nil && rebootQueued {
		_ = queueDeferredAWGSetup(ctx, opts.DataDir, nodeID, awgPlan)
	} else if awgPlan != nil {
		epHost := defaultStr(probe.PublicIP, "127.0.0.1")
		if pi, pErr := provisionFirstAdminPeer(ctx, opts.DataDir, nodeID, epHost, awgPlan); pErr == nil {
			peerInfo = pi
		} else {
			p.Warn("First peer auto-provisioning skipped: %v", pErr)
		}
	}
	if err := chownRecursive(opts.DataDir, uid, gid); err != nil {
		return err
	}
	if err := writeAndStartBootstrapUnits(ctx, opts, gid, serveEnv, agentTok, serveUnit, agentUnit); err != nil {
		return err
	}
	if !rebootQueued && waitHealth(ctx, "http://"+defaultLoopback+"/api/v1/health", 10*time.Second) {
		p.OK("Control Plane healthy on http://%s", defaultLoopback)
	}
	opts.VPNAddr = vpnAddr
	printDay1Handoff(out, opts, probe, setupTok, peerInfo, adminCreated, rebootQueued)
	if rebootQueued {
		_ = exec.CommandContext(ctx, "systemctl", "reboot").Start()
	}
	return nil
}

func buildBootstrapAWGPlan(opts *BootstrapOptions, engine domain.DataplaneEngine) (*vpn.AWG31UpgradePlan, error) {
	i1Val, err := resolveBootstrapI1(opts.I1)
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
		ListenPort:             opts.Port,
		SubnetPrefix:           "10.8.1",
		I1:                     i1Val,
		UpgradeKernelAndReboot: opts.UpgradeKernel,
	})
}

func resolveBootstrapVPNAddr(raw string, plan *vpn.AWG31UpgradePlan, probe *LocalProbe) string {
	if s := strings.TrimSpace(raw); s != "" {
		return s
	}
	if plan != nil {
		return plan.SubnetPrefix + ".1:443"
	}
	if probe != nil && probe.ExistingVPNGatewayIP != "" {
		return probe.ExistingVPNGatewayIP + ":443"
	}
	return ""
}

func resolveBootstrapEndpoint(raw string, plan *vpn.AWG31UpgradePlan, probe *LocalProbe) string {
	if s := strings.TrimSpace(raw); s != "" {
		return s
	}
	if probe == nil || probe.PublicIP == "" {
		return ""
	}
	if plan != nil {
		return fmt.Sprintf("%s:%d", probe.PublicIP, plan.ListenPort)
	}
	return probe.PublicIP
}

func writeAndStartBootstrapUnits(ctx context.Context, opts *BootstrapOptions, gid int, serveEnv, agentTok, serveUnit, agentUnit string) error {
	agentEnv := RenderEnvFile([][2]string{
		{"NEZIA_ENDPOINT", "unix://" + defaultUnixSock},
		{"NEZIA_AGENT_TOKEN", agentTok},
	})
	if err := WriteFileAtomic(filepath.Join(opts.ConfigDir, "serve.env"), serveEnv, 0o640); err != nil {
		return err
	}
	_ = os.Chown(filepath.Join(opts.ConfigDir, "serve.env"), 0, gid)
	if err := WriteFileAtomic(filepath.Join(opts.ConfigDir, "agent.env"), agentEnv, 0o600); err != nil {
		return err
	}
	if err := WriteFileAtomic("/etc/systemd/system/nezia.service", serveUnit, 0o644); err != nil {
		return err
	}
	if err := WriteFileAtomic("/etc/systemd/system/nezia-agent.service", agentUnit, 0o644); err != nil {
		return err
	}
	for _, cmd := range [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--now", "nezia.service"},
		{"systemctl", "enable", "--now", "nezia-agent.service"},
	} {
		if outBytes, runErr := exec.CommandContext(ctx, cmd[0], cmd[1:]...).CombinedOutput(); runErr != nil { //nolint:gosec // fixed systemctl commands
			return fmt.Errorf("%s: %w (%s)", strings.Join(cmd, " "), runErr, strings.TrimSpace(string(outBytes)))
		}
	}
	return nil
}
