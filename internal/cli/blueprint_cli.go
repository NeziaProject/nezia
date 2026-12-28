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

	"github.com/NeziaProject/nezia/internal/core/blueprint"
)

// RunBlueprint implements `nezia plan` and `nezia apply` declarative scenario commands (v1.12 §2).
func RunBlueprint(mode string, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && isHelpArg(args[0]) {
		_, _ = fmt.Fprintf(stdout, "Usage: nezia %s [-f topology.yaml | -preset home-gateway|roam-lan-mesh|ru-entry-smart -node <name>] [-exit <node>] [-lan-cidr <cidr>] [-home-ip <ip>] [-json]\n", mode)
		return 0
	}
	fs := flag.NewFlagSet("nezia "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	filePath := fs.String("f", "", "Blueprint YAML/JSON file path")
	preset := fs.String("preset", "", "Built-in scenario preset: home-gateway | roam-lan-mesh | ru-entry-smart")
	nodeName := fs.String("node", "", "Target node name (for -preset)")
	exitNode := fs.String("exit", "", "Exit node name (for -preset ru-entry-smart)")
	lanCIDR := fs.String("lan-cidr", "", "Home LAN CIDR (for -preset roam-lan-mesh)")
	homeIP := fs.String("home-ip", "", "Static home IP/CIDR for Stealth ACL (for -preset home-gateway)")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	payload := make(map[string]any)
	switch {
	case strings.TrimSpace(*filePath) != "":
		raw, err := os.ReadFile(*filePath) //nolint:gosec // user-specified blueprint file
		if err != nil {
			NewPrinter(stderr).Err("read %s: %v", *filePath, err)
			return 1
		}
		payload["yaml"] = string(raw)
	case strings.TrimSpace(*preset) != "":
		payload["preset"] = strings.TrimSpace(*preset)
		payload["node"] = strings.TrimSpace(*nodeName)
		payload["exit_node"] = strings.TrimSpace(*exitNode)
		payload["lan_cidr"] = strings.TrimSpace(*lanCIDR)
		payload["home_ip"] = strings.TrimSpace(*homeIP)
	default:
		_, _ = fmt.Fprintf(stderr, "Usage: nezia %s -f topology.yaml  OR  nezia %s -preset <id> -node <name>\n", mode, mode)
		return 2
	}

	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	endpoint := "/api/v1/fleet/blueprints/" + mode
	if mode == "plan" {
		var res blueprint.PlanResult
		if err := apiCli.DoJSON(ctx, http.MethodPost, endpoint, payload, &res); err != nil {
			NewPrinter(stderr).Err("blueprint plan failed: %v", err)
			return 1
		}
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(&res)
			return 0
		}
		p := NewPrinter(stdout)
		p.Banner("Nezia Blueprint Plan", fmt.Sprintf("+%d create · ~%d update · =%d noop · !%d warn", res.Summary.Create, res.Summary.Update, res.Summary.Noop, res.Summary.Warn))
		for _, s := range res.Steps {
			p.KV("["+strings.ToUpper(s.Action)+"] "+s.Target, s.Kind+": "+s.Detail)
		}
		return 0
	}

	var res blueprint.ApplyResult
	if err := apiCli.DoJSON(ctx, http.MethodPost, endpoint, payload, &res); err != nil {
		NewPrinter(stderr).Err("blueprint apply failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(&res)
		return 0
	}
	p := NewPrinter(stdout)
	p.Banner("Nezia Blueprint Apply", fmt.Sprintf("applied=%d failed=%d", res.Applied, res.Failed))
	for _, r := range res.Results {
		if r.OK {
			p.OK("%s (%s): %s", r.Target, r.Kind, r.Detail)
		} else {
			p.Err("%s (%s): %s", r.Target, r.Kind, r.Detail)
		}
	}
	if res.Failed > 0 {
		return 1
	}
	return 0
}
