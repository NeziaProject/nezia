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
)

// UninstallOptions controls clean removal of Nezia services while protecting existing VPNs.
type UninstallOptions struct {
	KeepVPN   bool
	PurgeData bool
	DataDir   string
	ConfigDir string
	BinPath   string
	DryRun    bool
}

// RunUninstall executes `nezia uninstall [--keep-vpn] [--purge-data]`.
func RunUninstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts UninstallOptions
	fs.BoolVar(&opts.KeepVPN, "keep-vpn", true, "Preserve native AmneziaWG/Xray configs and containers (default: true)")
	fs.BoolVar(&opts.PurgeData, "purge-data", false, "Delete SQLite database, PKI, and backups in data-dir")
	fs.StringVar(&opts.DataDir, "data-dir", defaultDataDir, "Persistent data directory")
	fs.StringVar(&opts.ConfigDir, "config-dir", defaultConfigDir, "Config directory")
	fs.StringVar(&opts.BinPath, "bin", "/usr/local/bin/nezia", "Installed nezia binary path")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "Print actions without mutating OS")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := ExecuteUninstall(ctx, &opts, stdout); err != nil {
		NewPrinter(stderr).Err("uninstall failed: %v", err)
		return 1
	}
	return 0
}

// ExecuteUninstall removes Nezia systemd services and config while preserving VPN dataplanes.
func ExecuteUninstall(ctx context.Context, opts *UninstallOptions, out io.Writer) error {
	p := NewPrinter(out)
	p.Banner("Uninstall Nezia 2.0", fmt.Sprintf("keep-vpn=%v · purge-data=%v", opts.KeepVPN, opts.PurgeData))

	units := []string{
		"/etc/systemd/system/nezia-agent.service",
		"/etc/systemd/system/nezia.service",
	}

	if opts.DryRun {
		p.Step("Dry-run: would stop/disable nezia.service and nezia-agent.service")
		for _, u := range units {
			p.KV("Remove unit", u)
		}
		p.KV("Remove config", opts.ConfigDir)
		if opts.PurgeData {
			p.KV("Purge data", opts.DataDir)
		} else {
			p.KV("Preserve data", opts.DataDir)
		}
		if opts.KeepVPN {
			p.OK("Existing AmneziaWG/Xray interfaces and containers will remain untouched")
		} else {
			p.Warn("Would stop and disable awg-quick@*.service units")
		}
		return nil
	}

	if os.Geteuid() != 0 {
		return errors.New("uninstall requires root privileges (use sudo)")
	}

	p.Step("Stopping and disabling systemd units...")
	for _, svc := range []string{"nezia-agent.service", "nezia.service"} {
		_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", svc).Run()
	}
	if !opts.KeepVPN {
		disableAWGQuickUnits(ctx, p)
	}
	for _, u := range units {
		_ = os.Remove(u)
	}
	_ = exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()

	p.Step("Removing configuration files...")
	_ = os.RemoveAll(opts.ConfigDir)
	if opts.PurgeData {
		p.Warn("Purging persistent data directory %s", opts.DataDir)
		_ = os.RemoveAll(opts.DataDir)
	} else {
		p.OK("Preserved database and backups in %s", opts.DataDir)
	}
	if opts.KeepVPN {
		p.OK("Preserved all VPN interfaces, containers, and firewall rules (--keep-vpn)")
	}
	_ = os.Remove(opts.BinPath)
	p.OK("Nezia uninstalled cleanly")
	return nil
}

func disableAWGQuickUnits(ctx context.Context, p *Printer) {
	seen := make(map[string]struct{})
	addUnit := func(unit string) {
		unit = strings.TrimSpace(unit)
		if !strings.HasPrefix(unit, "awg-quick@") || !strings.HasSuffix(unit, ".service") {
			return
		}
		seen[unit] = struct{}{}
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "awg-quick@*.service").Output(); err == nil { //nolint:gosec // fixed systemd query
		for line := range strings.SplitSeq(string(out), "\n") {
			if f := strings.Fields(line); len(f) > 0 {
				addUnit(f[0])
			}
		}
	}
	if matches, err := filepath.Glob("/etc/amnezia/amneziawg/*.conf"); err == nil {
		for _, m := range matches {
			base := strings.TrimSuffix(filepath.Base(m), ".conf")
			if base != "" {
				addUnit("awg-quick@" + base + ".service")
			}
		}
	}
	for unit := range seen {
		p.Warn("Stopping and disabling %s", unit)
		_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", unit).Run() //nolint:gosec // validated awg-quick@*.service unit
	}
}
