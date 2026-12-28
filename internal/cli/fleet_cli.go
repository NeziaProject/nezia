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
	"strings"
	"time"
)

// RunFleet implements remote/local `nezia fleet <status|link>` against the Control Plane API.
func RunFleet(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia fleet <status|link> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "status":
		return runFleetStatus(args[1:], stdout, stderr)
	case "link":
		return runFleetLink(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia fleet: unknown subcommand %q (expected status|link)\n", args[0])
		return 2
	}
}

func runFleetStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia fleet status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output raw JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var res struct {
		Nodes []struct {
			ID                 string `json:"id"`
			Name               string `json:"name"`
			Role               string `json:"role"`
			Engine             string `json:"engine"`
			Status             string `json:"status"`
			Endpoint           string `json:"endpoint"`
			AgentVersion       string `json:"agent_version"`
			IsControlPlane     bool   `json:"is_control_plane"`
			PeerCount          int    `json:"peer_count"`
			DesiredGeneration  int64  `json:"desired_generation"`
			ReportedGeneration int64  `json:"reported_generation"`
			LastAudit          *struct {
				Score string `json:"score"`
			} `json:"last_audit"`
		} `json:"nodes"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodGet, "/api/v1/nodes", nil, &res); err != nil {
		NewPrinter(stderr).Err("fleet status failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return 0
	}
	p := NewPrinter(stdout)
	p.Banner("Nezia Fleet Status", fmt.Sprintf("%d node(s) · %s", len(res.Nodes), apiCli.BaseURL))
	for i := range res.Nodes {
		n := &res.Nodes[i]
		score := "—"
		if n.LastAudit != nil && n.LastAudit.Score != "" {
			score = n.LastAudit.Score
		}
		cpTag := ""
		if n.IsControlPlane {
			cpTag = " [CP]"
		}
		syncState := "synced"
		if n.ReportedGeneration < n.DesiredGeneration {
			syncState = fmt.Sprintf("pending(%d/%d)", n.ReportedGeneration, n.DesiredGeneration)
		}
		p.KV(n.Name+cpTag, fmt.Sprintf("role=%s status=%s ver=%s engine=%s peers=%d audit=%s %s",
			n.Role, n.Status, defaultStr(n.AgentVersion, "?"), n.Engine, n.PeerCount, score, syncState))
	}
	return 0
}

func runFleetLink(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia fleet link", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromNode := fs.String("from", "", "Source node name or ID (e.g. ru-entry-1)")
	toNode := fs.String("to", "", "Target node name or ID (e.g. nl-home)")
	role := fs.String("role", "backup-exit", "Link role: primary-exit | backup-exit | mesh")
	preset := fs.String("preset", "dtls", "AWG CPS preset when creating infra interface: dtls | quic")
	priority := fs.Int("priority", 0, "Optional uplink priority (1 = primary)")
	destCIDRs := fs.String("dest-cidrs", "", "Comma-separated destination CIDRs for role=mesh")
	autoACL := fs.Bool("auto-stealth-acl", true, "Automatically admit source IP in target Stealth ACL")
	createInfra := fs.Bool("create-infra", true, "Automatically create an isolated infra interface on target when needed")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*fromNode) == "" || strings.TrimSpace(*toNode) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia fleet link -from <node> -to <node> [-role primary-exit|backup-exit|mesh] [-preset dtls|quic] [-priority N] [-json]")
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var cidrs []string
	for part := range strings.SplitSeq(*destCIDRs, ",") {
		if s := strings.TrimSpace(part); s != "" {
			cidrs = append(cidrs, s)
		}
	}
	payload := map[string]any{
		"from_node":          strings.TrimSpace(*fromNode),
		"to_node":            strings.TrimSpace(*toNode),
		"role":               strings.TrimSpace(*role),
		"preset":             strings.TrimSpace(*preset),
		"priority":           *priority,
		"auto_stealth_acl":   *autoACL,
		"create_infra_iface": *createInfra,
		"dest_cidrs":         cidrs,
	}
	var out map[string]any
	if err := apiCli.DoJSON(ctx, http.MethodPost, "/api/v1/fleet/links", payload, &out); err != nil {
		NewPrinter(stderr).Err("fleet link failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return 0
	}
	p := NewPrinter(stdout)
	p.OK("Linked %s -> %s (role=%s, status=%v)", *fromNode, *toNode, *role, out["status"])
	if msg, ok := out["message"].(string); ok && msg != "" {
		p.Step("%s", msg)
	}
	return 0
}
