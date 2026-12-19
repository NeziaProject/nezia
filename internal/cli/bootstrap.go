// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
)

const (
	defaultDataDir   = "/var/lib/nezia"
	defaultConfigDir = "/etc/nezia"
	defaultUnixSock  = "/run/nezia/agent.sock"
	defaultLoopback  = "127.0.0.1:8443"
)

// BootstrapOptions configures single-VDS Control Plane + local agent installation.
type BootstrapOptions struct {
	Lite      bool
	Domain    string
	VPNAddr   string
	Endpoint  string
	NodeName  string
	DataDir   string
	ConfigDir string
	BinPath   string
	DryRun    bool
}

// RunBootstrap executes `nezia bootstrap` (greenfield or --lite/--adopt).
func RunBootstrap(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts BootstrapOptions
	adoptAlias := false
	fs.BoolVar(&opts.Lite, "lite", false, "Nezia Lite mode: adopt existing AmneziaWG/Xray with Safe-Merge")
	fs.BoolVar(&adoptAlias, "adopt", false, "Alias for --lite (zero-downtime Safe-Merge adoption)")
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

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := ExecuteBootstrap(ctx, &opts, stdout); err != nil {
		NewPrinter(stderr).Err("bootstrap failed: %v", err)
		return 1
	}
	return 0
}

// ExecuteBootstrap performs discovery, state seeding, privilege separation, and systemd install.
func ExecuteBootstrap(ctx context.Context, opts *BootstrapOptions, out io.Writer) error {
	p := NewPrinter(out)
	modeLabel := "Core Greenfield"
	if opts.Lite {
		modeLabel = "Nezia Lite (Safe-Merge Adopt)"
	}
	p.Banner("Bootstrap — "+modeLabel, buildinfo.Summary("nezia"))

	engine := driver.DetectEngine(ctx)
	adopted := driver.DiscoverAdopted(ctx)
	safeMerge := opts.Lite || len(adopted) > 0
	p.OK("Dataplane engine detected: %s (existing instances: %d, safe_merge=%v)", engine, len(adopted), safeMerge)

	nodeName := strings.TrimSpace(opts.NodeName)
	if nodeName == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			nodeName = h
		} else {
			nodeName = "nezia-local"
		}
	}

	serveEnv := RenderEnvFile([][2]string{
		{"NEZIA_DATA_DIR", opts.DataDir},
		{"NEZIA_LOOPBACK_ADDR", defaultLoopback},
		{"NEZIA_AGENT_SOCK", defaultUnixSock},
		{"NEZIA_VPN_ADDR", strings.TrimSpace(opts.VPNAddr)},
		{"NEZIA_DOMAIN", strings.TrimSpace(opts.Domain)},
	})
	serveUnit := RenderServeUnit(&ServeUnitConfig{
		BinPath:        opts.BinPath,
		DataDir:        opts.DataDir,
		EnvFile:        filepath.Join(opts.ConfigDir, "serve.env"),
		NeedBindLowTCP: opts.Domain != "" || strings.HasSuffix(opts.VPNAddr, ":443"),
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
		p.KV("serve.env", strings.TrimSpace(serveEnv))
		_, _ = fmt.Fprintf(out, "\n--- nezia.service ---\n%s\n--- nezia-agent.service ---\n%s", serveUnit, agentUnit)
		return nil
	}

	if os.Geteuid() != 0 {
		return errors.New("bootstrap requires root privileges (use sudo)")
	}

	p.Step("Creating unprivileged system user 'nezia' and state directories...")
	uid, gid, err := ensureNeziaUser(ctx)
	if err != nil {
		return err
	}
	if mkErr := os.MkdirAll(opts.DataDir, 0o750); mkErr != nil {
		return fmt.Errorf("mkdir data dir: %w", mkErr)
	}
	if mkErr := os.MkdirAll(opts.ConfigDir, 0o750); mkErr != nil {
		return fmt.Errorf("mkdir config dir: %w", mkErr)
	}

	p.Step("Initializing SQLite WAL database, local node token, and Day-1 setup token...")
	agentTok, setupTok, err := seedLocalState(ctx, opts.DataDir, nodeName, opts.Endpoint, engine, safeMerge)
	if err != nil {
		return err
	}
	if err := chownRecursive(opts.DataDir, uid, gid); err != nil {
		return err
	}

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

	p.Step("Installing privilege-separated systemd services...")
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

	if waitHealth(ctx, "http://"+defaultLoopback+"/api/v1/health", 10*time.Second) {
		p.OK("Control Plane healthy on http://%s", defaultLoopback)
	} else {
		p.Warn("Control Plane still starting; check `journalctl -u nezia -f`")
	}

	p.Banner("Ready for Day-1 Setup", "Keep this one-time onboarding link private (expires in 30m)")
	if opts.Domain != "" {
		p.KV("Public URL", fmt.Sprintf("https://%s/setup?token=%s", opts.Domain, setupTok))
	} else {
		p.KV("Emergency Tunnel", "ssh -L 8443:127.0.0.1:8443 root@<your-vds>")
		p.KV("Setup URL", "http://127.0.0.1:8443/setup?token="+setupTok)
	}
	p.KV("Status Command", "nezia status")
	return nil
}
