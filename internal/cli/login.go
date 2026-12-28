// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// RunLogin implements `nezia login <url> -token <service-token>` to configure the remote thin CLI.
func RunLogin(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia login <url> -token <service-token> [-ca <ca.crt>] [-insecure-vpn] [-context <path>]")
		return 0
	}
	var posURL string
	flagArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		posURL = args[0]
		flagArgs = args[1:]
	}
	fs := flag.NewFlagSet("nezia login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	urlFlag := fs.String("url", posURL, "Control Plane URL (e.g. https://10.8.1.1 or http://127.0.0.1:8000)")
	token := fs.String("token", os.Getenv("NEZIA_SERVICE_TOKEN"), "X-Service-Token from `nezia service-token ensure`")
	caFile := fs.String("ca", "", "Optional CA certificate PEM for self-signed VPN HTTPS")
	insecureVPN := fs.Bool("insecure-vpn", false, "Skip TLS verification for self-signed VPN gateway IP (e.g. https://10.8.1.1)")
	ctxPath := fs.String("context", DefaultContextPath(), "Context YAML path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if strings.TrimSpace(*urlFlag) == "" && fs.NArg() > 0 {
		*urlFlag = fs.Arg(0)
	}
	if strings.TrimSpace(*urlFlag) == "" || strings.TrimSpace(*token) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia login <url> -token <service-token> [-ca <ca.crt>] [-insecure-vpn]")
		return 2
	}

	cliCtx := &ClientContext{
		URL:         strings.TrimRight(strings.TrimSpace(*urlFlag), "/"),
		Token:       strings.TrimSpace(*token),
		CAFile:      strings.TrimSpace(*caFile),
		InsecureVPN: *insecureVPN,
	}
	apiCli, err := NewAPIClient(cliCtx)
	if err != nil {
		NewPrinter(stderr).Err("login failed: %v", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var probe struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodGet, "/api/v1/nodes", nil, &probe); err != nil {
		NewPrinter(stderr).Err("cannot authenticate against %s: %v", cliCtx.URL, err)
		return 1
	}
	if err := SaveCLIContext(*ctxPath, cliCtx); err != nil {
		NewPrinter(stderr).Err("save context %s: %v", *ctxPath, err)
		return 1
	}
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(map[string]any{
			"ok":           true,
			"url":          cliCtx.URL,
			"context_path": *ctxPath,
			"nodes_count":  len(probe.Nodes),
		})
		return 0
	}
	p := NewPrinter(stdout)
	p.OK("Logged in to %s (%d nodes visible)", cliCtx.URL, len(probe.Nodes))
	p.KV("Context", *ctxPath)
	return 0
}

// RunLogout removes the saved remote CLI context file.
func RunLogout(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia logout", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ctxPath := fs.String("context", DefaultContextPath(), "Context YAML path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := os.Remove(*ctxPath); err != nil && !os.IsNotExist(err) {
		NewPrinter(stderr).Err("remove %s: %v", *ctxPath, err)
		return 1
	}
	NewPrinter(stdout).OK("Removed CLI context %s", *ctxPath)
	return 0
}

// RunContext displays the active remote or local CLI context without revealing the raw token.
func RunContext(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia context", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ctxPath := fs.String("context", DefaultContextPath(), "Context YAML path")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	_, resolved, err := ResolveAPIClient("", "", *ctxPath)
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	masked := redactCLIValue(resolved.Token)
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(map[string]any{
			"url":          resolved.URL,
			"token_prefix": masked,
			"ca_file":      resolved.CAFile,
			"insecure_vpn": resolved.InsecureVPN,
			"context_path": *ctxPath,
		})
		return 0
	}
	p := NewPrinter(stdout)
	p.Banner("Nezia CLI Context", *ctxPath)
	p.KV("URL", resolved.URL)
	p.KV("Token", masked)
	if resolved.CAFile != "" {
		p.KV("CA File", resolved.CAFile)
	}
	if resolved.InsecureVPN {
		p.KV("TLS Verify", "skipped (VPN gateway)")
	}
	return 0
}

func redactCLIValue(tok string) string {
	if len(tok) <= 8 {
		return "****"
	}
	return tok[:4] + "…" + tok[len(tok)-4:]
}
