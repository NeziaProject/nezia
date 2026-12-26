// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Command nezia-agent is the lightweight pull-only edge agent for remote fleet nodes.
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
	"syscall"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/runner"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "--help":
			_, _ = fmt.Fprintln(stdout, buildinfo.Summary("nezia-agent"))
			_, _ = fmt.Fprintln(stdout, "Usage: nezia-agent [run|doctor|version]")
			return 0
		case "version", "-v", "--version":
			_, _ = fmt.Fprintln(stdout, buildinfo.Summary("nezia-agent"))
			return 0
		case "doctor":
			return runDoctor(stdout, stderr)
		case "run":
			args = args[1:]
		}
	}
	return runAgent(args, stderr)
}

func runDoctor(stdout, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sys := audit.InspectSystem(ctx)
	rep := &agentv1.AuditReport{System: sys}
	rep.Score = audit.ComputeScore(rep)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		_, _ = fmt.Fprintf(stderr, "encode doctor report: %v\n", err)
		return 1
	}
	return 0
}

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func runAgent(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia-agent", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", envFirst("NEZIA_ENDPOINT", "NEZIA_AGENT_MP_ENDPOINT"), "Management Plane URL or unix:///path/to/agent.sock")
	token := fs.String("token", os.Getenv("NEZIA_AGENT_TOKEN"), "Node authentication token")
	caCert := fs.String("ca-cert", envFirst("NEZIA_CA_CERT", "NEZIA_AGENT_CA_CERT"), "mTLS CA certificate path")
	clientCert := fs.String("client-cert", envFirst("NEZIA_CLIENT_CERT", "NEZIA_AGENT_CLIENT_CERT"), "mTLS client certificate path")
	clientKey := fs.String("client-key", envFirst("NEZIA_CLIENT_KEY", "NEZIA_AGENT_CLIENT_KEY"), "mTLS client key path")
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
