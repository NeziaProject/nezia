// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Command nezia is the unified Nezia 2.0 Control Plane & CLI binary (ADR-0011).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/cli"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/dataplane/runner"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "version", "-v", "--version":
		_, _ = fmt.Fprintln(stdout, buildinfo.Summary("nezia"))
		return 0
	case "serve":
		return runServe(args[1:], stderr)
	case "bootstrap":
		return cli.RunBootstrap(args[1:], stdout, stderr)
	case "uninstall":
		return cli.RunUninstall(args[1:], stdout, stderr)
	case "status":
		return cli.RunStatus(args[1:], stdout, stderr)
	case "update":
		return cli.RunUpdate(args[1:], stdout, stderr)
	case "backup":
		return cli.RunBackup(args[1:], stdout, stderr)
	case "promote-cp":
		return cli.RunPromoteCP(args[1:], stdout, stderr)
	case "uplinks":
		return cli.RunUplinks(args[1:], stdout, stderr)
	case "smart-entry":
		return cli.RunSmartEntry(args[1:], stdout, stderr)
	case "enrol-ssh":
		return cli.RunEnrolSSH(args[1:], stdout, stderr)
	case "migrate-pg":
		return cli.RunMigratePG(args[1:], stdout, stderr)
	case "setup-token":
		return runSetupToken(args[1:], stdout, stderr)
	case "service-token":
		return cli.RunServiceToken(args[1:], stdout, stderr)
	case "login":
		return cli.RunLogin(args[1:], stdout, stderr)
	case "logout":
		return cli.RunLogout(args[1:], stdout, stderr)
	case "context":
		return cli.RunContext(args[1:], stdout, stderr)
	case "fleet":
		return cli.RunFleet(args[1:], stdout, stderr)
	case "peer":
		return cli.RunPeer(args[1:], stdout, stderr)
	case "plan":
		return cli.RunBlueprint("plan", args[1:], stdout, stderr)
	case "apply":
		return cli.RunBlueprint("apply", args[1:], stdout, stderr)
	case "mcp":
		return cli.RunMCP(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "cps-gen":
		return cli.RunCPSGen(args[1:], stdout, stderr)
	case "agent":
		return runAgent(args[1:], stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia: unknown command %q (run 'nezia help' for usage)\n", args[0])
		return 2
	}
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "--fleet" || a == "-fleet" {
			return cli.RunFleetDoctor(args, stdout, stderr)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sys := audit.InspectSystem(ctx)
	adopted := driver.DiscoverAdopted(ctx)
	insts := make([]agentv1.VPNInstanceAudit, 0, len(adopted))
	for i := range adopted {
		a := &adopted[i]
		ia := agentv1.VPNInstanceAudit{
			Name:       a.Container,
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
				ia.Warnings = append(ia.Warnings, audit.CheckPeerRoutedCIDRs(ctx, awg.IfaceName(a.ConfigPath), a.Interface, a.Peers)...)
			}
		}
		insts = append(insts, ia)
	}
	rep := &agentv1.AuditReport{System: sys, Instances: insts}
	rep.Score = audit.ComputeScore(rep)
	payload := struct {
		*agentv1.AuditReport
		SmartEntry *audit.SmartEntryDoctor `json:"smart_entry,omitempty"`
	}{
		AuditReport: rep,
		SmartEntry:  audit.InspectSmartEntry(ctx),
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		_, _ = fmt.Fprintf(stderr, "encode doctor report: %v\n", err)
		return 1
	}
	return 0
}

func runAgent(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia agent", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", os.Getenv("NEZIA_ENDPOINT"), "Management Plane URL or unix:///run/nezia/agent.sock")
	token := fs.String("token", os.Getenv("NEZIA_AGENT_TOKEN"), "Node authentication token")
	caCert := fs.String("ca-cert", os.Getenv("NEZIA_CA_CERT"), "mTLS CA certificate path")
	clientCert := fs.String("client-cert", os.Getenv("NEZIA_CLIENT_CERT"), "mTLS client certificate path")
	clientKey := fs.String("client-key", os.Getenv("NEZIA_CLIENT_KEY"), "mTLS client key path")
	pollSec := fs.Int("poll", 30, "Default poll interval in seconds")
	logLevel := fs.String("log-level", "info", "Log level (debug|info|warn|error)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	log := logger.New(stderr, *logLevel, "nezia-agent")
	cli, err := agentv1.NewClient(&agentv1.ClientConfig{
		Endpoint:   *endpoint,
		NodeToken:  *token,
		CACertPath: *caCert,
		CertPath:   *clientCert,
		KeyPath:    *clientKey,
	})
	if err != nil {
		log.Error("agent configuration invalid", logger.KeyError, err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	r := runner.New(cli, &runner.HostApplier{Log: log}, log, &runner.Config{
		PollInterval: time.Duration(*pollSec) * time.Second,
	})
	if err := r.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("agent exited with error", logger.KeyError, err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, buildinfo.Summary("nezia"))
	_, _ = fmt.Fprintln(w, "Usage: nezia <command> [flags]")
	_, _ = fmt.Fprintln(w, "")
	_, _ = fmt.Fprintln(w, "Commands (ADR-0011):")
	_, _ = fmt.Fprintln(w, "  serve        Run unprivileged Control Plane (API, Svelte 5 WebUI, SQLite, Bot)")
	_, _ = fmt.Fprintln(w, "  agent        Run pull-only local/remote node agent (/agent/v1)")
	_, _ = fmt.Fprintln(w, "  bootstrap    Install Nezia Core (greenfield) or Nezia Lite (--lite / --adopt)")
	_, _ = fmt.Fprintln(w, "  uninstall    Remove Nezia services (--keep-vpn preserves native Amnezia)")
	_, _ = fmt.Fprintln(w, "  status         Show service health, security audit score, and VPN instances")
	_, _ = fmt.Fprintln(w, "  backup         Export, verify, or restore encrypted Control Plane bundles")
	_, _ = fmt.Fprintln(w, "  enrol-ssh      One-shot TOFU SSH bootstrap for a remote fleet/relay node")
	_, _ = fmt.Fprintln(w, "  promote-cp     Promote a restored backup onto a new Control Plane host")
	_, _ = fmt.Fprintln(w, "  uplinks        Manage Multi-Exit backbone uplinks and failover")
	_, _ = fmt.Fprintln(w, "  smart-entry    Manage Mode B Smart Entry ULM lists and embedded Go DNS")
	_, _ = fmt.Fprintln(w, "  login          Authenticate remote thin CLI against a Control Plane")
	_, _ = fmt.Fprintln(w, "  fleet          Inspect fleet status or link nodes (status|link)")
	_, _ = fmt.Fprintln(w, "  peer           List or export VPN peer configs (list|export)")
	_, _ = fmt.Fprintln(w, "  plan           Dry-run a declarative YAML/preset scenario blueprint")
	_, _ = fmt.Fprintln(w, "  apply          Idempotently apply a declarative scenario blueprint")
	_, _ = fmt.Fprintln(w, "  mcp            Run built-in stdio MCP server (read-only by default)")
	_, _ = fmt.Fprintln(w, "  doctor         Run host D-47/D-50 audit (or --fleet for remote 6-stage check)")
	_, _ = fmt.Fprintln(w, "  cps-gen        Generate an offline RFC-valid AmneziaWG CPS I1 signature")
	_, _ = fmt.Fprintln(w, "  setup-token    Issue a fresh one-time /setup admin onboarding token")
	_, _ = fmt.Fprintln(w, "  service-token  Show, ensure, or rotate local X-Service-Token in serve.env")
	_, _ = fmt.Fprintln(w, "  migrate-pg     Migrate a Nezia v1 PostgreSQL database to v2 SQLite")
	_, _ = fmt.Fprintln(w, "  update         Fail-closed SHA-256 OTA upgrade with rollback")
	_, _ = fmt.Fprintln(w, "  version        Print build version information")
}
