// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
)

const defaultServeEnvPath = "/etc/nezia/serve.env"

// RunServiceToken implements `nezia service-token <show|ensure|rotate>` for local M2M / AI-agent API auth (P1-4).
func RunServiceToken(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia service-token <show|ensure|rotate> [-env /etc/nezia/serve.env] [-no-restart]")
		return 0
	}
	action := args[0]
	if action != "show" && action != "ensure" && action != "rotate" {
		_, _ = fmt.Fprintf(stderr, "nezia service-token: unknown subcommand %q (expected show|ensure|rotate)\n", action)
		return 2
	}
	fs := flag.NewFlagSet("nezia service-token "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	envPath := fs.String("env", defaultServeEnvPath, "Path to serve.env")
	noRestart := fs.Bool("no-restart", false, "Do not restart nezia.service after updating serve.env")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	tok, changed, err := ManageServiceToken(*envPath, action)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "service-token %s failed: %v\n", action, err)
		return 1
	}
	if tok == "" {
		_, _ = fmt.Fprintln(stderr, "NEZIA_SERVICE_TOKEN is not set (run `nezia service-token ensure` to create one)")
		return 1
	}
	if changed && !*noRestart && os.Geteuid() == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, gid, uErr := ensureNeziaUser(ctx); uErr == nil {
			_ = os.Chown(*envPath, 0, gid)
		}
		_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia.service").Run()
	}
	_, _ = fmt.Fprintln(stdout, tok)
	return 0
}

// ManageServiceToken reads, ensures, or rotates NEZIA_SERVICE_TOKEN in envPath atomically.
func ManageServiceToken(envPath, action string) (token string, changed bool, err error) {
	vals, order := readKeyValFile(envPath)
	cur := strings.TrimSpace(vals["NEZIA_SERVICE_TOKEN"])
	switch action {
	case "show":
		return cur, false, nil
	case "ensure":
		if cur != "" {
			return cur, false, nil
		}
	case "rotate":
		// Always generate a fresh token.
	default:
		return "", false, fmt.Errorf("unsupported action %q", action)
	}

	nextTok, err := auth.RandomToken(32)
	if err != nil {
		return "", false, err
	}
	if _, existed := vals["NEZIA_SERVICE_TOKEN"]; !existed {
		order = append(order, "NEZIA_SERVICE_TOKEN")
	}
	vals["NEZIA_SERVICE_TOKEN"] = nextTok

	var b strings.Builder
	for _, k := range order {
		if v, ok := vals[k]; ok && strings.TrimSpace(v) != "" {
			fmt.Fprintf(&b, "%s=%s\n", k, strings.TrimSpace(v))
		}
	}
	if err := WriteFileAtomic(envPath, b.String(), 0o640); err != nil {
		return "", false, err
	}
	return nextTok, true, nil
}

func readKeyValFile(path string) (vals map[string]string, order []string) {
	vals = make(map[string]string)
	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured env file path
	if err != nil {
		return vals, order
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, seen := vals[k]; !seen {
			order = append(order, k)
		}
		vals[k] = strings.TrimSpace(v)
	}
	return vals, order
}
