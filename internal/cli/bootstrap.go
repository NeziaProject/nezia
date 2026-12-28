// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"io"
	"os"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
)

const (
	defaultDataDir   = "/var/lib/nezia"
	defaultConfigDir = "/etc/nezia"
	defaultUnixSock  = "/run/nezia/agent.sock"
	defaultLoopback  = "127.0.0.1:8000"
)

// BootstrapOptions configures single-VDS Control Plane or Agent-Only installation.
type BootstrapOptions struct {
	Role           string
	Engine         string
	Lite           bool
	SafeMerge      bool
	SetupAWG       bool
	NoDefaultPeer  bool
	Port           int
	I1             string
	Harden         bool
	SSHPort        int
	StealthACL     string
	UpgradeKernel  bool
	AdminUser      string
	AdminPass      string
	AgentOnly      bool
	CPURL          string
	Token          string
	Lang           string
	NonInteractive bool
	Domain         string
	VPNAddr        string
	Endpoint       string
	NodeName       string
	DataDir        string
	ConfigDir      string
	BinPath        string
	DryRun         bool
}

// RunBootstrap executes `nezia bootstrap` (interactive wizard or scripted flags).
func RunBootstrap(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts BootstrapOptions
	adoptAlias := false
	fs.StringVar(&opts.Role, "role", "", "Node role (standalone|entry|exit|relay)")
	fs.StringVar(&opts.Engine, "engine", "", "Dataplane engine (auto|kernel|userspace|docker)")
	fs.BoolVar(&opts.Lite, "lite", false, "Nezia Lite mode: adopt existing AmneziaWG/Xray with Safe-Merge")
	fs.BoolVar(&adoptAlias, "adopt", false, "Alias for --lite (zero-downtime Safe-Merge adoption)")
	fs.BoolVar(&opts.SafeMerge, "safe-merge", false, "Preserve existing peers during reconciliation")
	fs.BoolVar(&opts.SetupAWG, "setup-awg", false, "Deploy fresh AmneziaWG 3.1+ Mode A interface during bootstrap")
	fs.BoolVar(&opts.NoDefaultPeer, "no-default-peer", false, "Skip creating Day-1 admin peer during --setup-awg (for backup restore targets)")
	fs.IntVar(&opts.Port, "port", 0, "AWG 3.1+ UDP listen port (0 = conflict-free random 30000-60000)")
	fs.StringVar(&opts.I1, "i1", "auto", "CPS I1 mimicry (auto|quic|dtls|dns|stun|none|<raw CPS>)")
	fs.BoolVar(&opts.Harden, "harden", false, "Queue baseline D-47 host hardening (BBR, CVE, Swap, Fail2Ban)")
	fs.IntVar(&opts.SSHPort, "ssh-port", 0, "Atomically move OpenSSH to custom port on first reconcile (with --harden)")
	fs.StringVar(&opts.StealthACL, "stealth-acl", "", "Comma-separated source IP/CIDR allowlist for the bootstrapped AWG port")
	fs.BoolVar(&opts.UpgradeKernel, "upgrade-kernel", false, "Explicitly consent to kernel upgrade & reboot if headers missing")
	fs.StringVar(&opts.AdminUser, "admin-user", "", "Optional initial WebUI admin username")
	fs.StringVar(&opts.AdminPass, "admin-pass", "", "Optional initial WebUI admin password (min 8 chars)")
	fs.BoolVar(&opts.AgentOnly, "agent-only", false, "Install pull-only nezia-agent connected to an external Control Plane")
	fs.StringVar(&opts.CPURL, "cp-url", "", "External Control Plane URL (with --agent-only)")
	fs.StringVar(&opts.Token, "token", "", "Agent token NEZIA_AGENT_TOKEN (with --agent-only)")
	fs.StringVar(&opts.Lang, "lang", "", "Installer language (ru|en)")
	fs.BoolVar(&opts.NonInteractive, "non-interactive", false, "Skip interactive TTY prompts")
	fs.StringVar(&opts.Domain, "domain", "", "Optional public HTTPS domain for Let's Encrypt ACME")
	fs.StringVar(&opts.VPNAddr, "vpn-addr", "", "Optional VPN-First HTTPS bind (e.g. 10.8.1.1:443)")
	fs.StringVar(&opts.Endpoint, "endpoint", "", "Public VPN endpoint host:port advertised to clients")
	fs.StringVar(&opts.NodeName, "node-name", "", "Local node name (defaults to hostname)")
	fs.StringVar(&opts.DataDir, "data-dir", defaultDataDir, "Persistent SQLite/PKI directory")
	fs.StringVar(&opts.ConfigDir, "config-dir", defaultConfigDir, "Environment config directory")
	fs.StringVar(&opts.BinPath, "bin", "/usr/local/bin/nezia", "Installed nezia binary path")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "Render plan and systemd units without mutating OS")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts.Lite = opts.Lite || adoptAlias
	if opts.Lite {
		opts.SafeMerge = true
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	hasScriptedIntent := opts.AgentOnly || opts.Lite || opts.SetupAWG || opts.Role != "" || opts.Engine != ""
	if !opts.NonInteractive && !opts.DryRun && !hasScriptedIntent && isInteractiveInput(os.Stdin) {
		probe := ProbeLocalHost(ctx)
		if err := runInteractiveWizard(&opts, probe, os.Stdin, stdout); err != nil {
			NewPrinter(stderr).Err("bootstrap cancelled: %v", err)
			return 1
		}
	}

	if err := ExecuteBootstrap(ctx, &opts, stdout); err != nil {
		NewPrinter(stderr).Err("bootstrap failed: %v", err)
		return 1
	}
	return 0
}

func parseBootstrapRole(raw string) domain.NodeRole {
	switch domain.NodeRole(strings.ToLower(strings.TrimSpace(raw))) {
	case domain.NodeRoleEntry:
		return domain.NodeRoleEntry
	case domain.NodeRoleExit:
		return domain.NodeRoleExit
	case domain.NodeRoleRelay:
		return domain.NodeRoleRelay
	default:
		return domain.NodeRoleStandalone
	}
}

func parseBootstrapEngine(ctx context.Context, raw string, lite bool) domain.DataplaneEngine {
	switch domain.DataplaneEngine(strings.ToLower(strings.TrimSpace(raw))) {
	case domain.EngineKernel:
		return domain.EngineKernel
	case domain.EngineUserspace:
		return domain.EngineUserspace
	case domain.EngineDocker:
		return domain.EngineDocker
	default:
		if lite {
			return domain.EngineDocker
		}
		return driver.DetectEngine(ctx)
	}
}

func resolveNodeName(raw string) string {
	if s := strings.TrimSpace(raw); s != "" {
		return s
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "nezia-local"
}
