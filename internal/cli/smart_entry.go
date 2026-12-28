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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/ulm"
)

// RunSmartEntry implements `nezia smart-entry <status|enable|sync|lists|probe>` (F-05, v1.12).
func RunSmartEntry(args []string, stdout, stderr io.Writer) int {
	p := NewPrinter(stdout)
	if len(args) == 0 || isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia smart-entry <status|enable|sync|lists|probe> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "status":
		return runSmartEntryStatus(args[1:], p, stderr)
	case "enable":
		return runSmartEntryEnable(args[1:], p, stderr)
	case "sync":
		return runSmartEntrySync(args[1:], p, stderr)
	case "lists":
		return runSmartEntryLists(p)
	case "probe":
		return runSmartEntryProbe(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia smart-entry: unknown subcommand %q (expected status|enable|sync|lists|probe)\n", args[0])
		return 2
	}
}

func runSmartEntryProbe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia smart-entry probe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	nodeRef := fs.String("node", "", "Entry node name or ID")
	domainName := fs.String("domain", "", "Domain or IPv4 address to test")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" || strings.TrimSpace(*domainName) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia smart-entry probe -node <name|id> -domain <host> [-json]")
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	nodeID, nodeName, err := apiCli.ResolveNodeID(ctx, *nodeRef)
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	var out struct {
		Input   string `json:"input"`
		Route   string `json:"route"`
		List    string `json:"list"`
		Enabled bool   `json:"enabled"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodPost, "/api/v1/nodes/"+nodeID+"/smart-entry/probe", map[string]string{
		"domain": strings.TrimSpace(*domainName),
	}, &out); err != nil {
		NewPrinter(stderr).Err("probe failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return 0
	}
	p := NewPrinter(stdout)
	p.OK("%s (%s): %s -> %s (list=%s)", nodeName, out.Input, out.Input, strings.ToUpper(out.Route), defaultStr(out.List, "none"))
	return 0
}

func runSmartEntryLists(p *Printer) int {
	p.Banner("Built-in ULM 2.0 Catalog (Amnis Parity)", "17 curated & community lists")
	for _, item := range ulm.BuiltinCatalog() {
		route := "vpn"
		if item.RouteID == ulm.RouteBypass {
			route = "bypass"
		}
		def := ""
		if item.DefaultEnabled {
			def = " [default]"
		}
		p.KV(item.ID, fmt.Sprintf("%s (%s, %s)%s — %s", item.Name, item.Category, route, def, item.Description))
	}
	return 0
}

func runSmartEntryStatus(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia smart-entry status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	nodeRef := fs.String("node", "", "Entry node name or ID")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia smart-entry status -node <name|id>")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, svc, err := openFleetCLI(ctx, *dataDir)
	if err != nil {
		p.Err("%v", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	node, err := findNodeByRef(ctx, db, *nodeRef)
	if err != nil {
		p.Err("node %q: %v", *nodeRef, err)
		return 1
	}
	pol := svc.GetSmartEntryPolicy(ctx, node.ID)
	st := svc.GetSmartEntryStatus(ctx, node.ID)
	p.Banner("Mode B Smart Entry Status", node.Name)
	if pol == nil {
		p.Step("Smart Entry is not configured on %s", node.Name)
		return 0
	}
	p.KV("Enabled", strconv.FormatBool(pol.Enabled))
	p.KV("Lists", strings.Join(pol.EnabledLists, ", "))
	p.KV("Custom Rules", fmt.Sprintf("vpn=%d bypass=%d", len(pol.CustomVPN), len(pol.CustomBypass)))
	if st != nil {
		p.KV("Embedded Go DNS", fmt.Sprintf("running=%v addr=%s queries=%d cache_hit=%.1f%%", st.DNSRunning, st.DNSListenAddr, st.QueriesTotal, st.CacheHitPct))
		p.KV("table inet brain", fmt.Sprintf("active=%v vpn_domains=%d vpn_cidrs=%d live_vpn_dst=%d", st.BrainNFTActive, st.VPNDomains, st.VPNCIDRs, st.VPNDstLiveCount))
		p.KV("Last Sync", defaultStr(st.LastSyncAt, "never"))
		if st.LastSyncError != "" {
			p.Warn("Last sync warning: %s", st.LastSyncError)
		}
	}
	return 0
}

func runSmartEntryEnable(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia smart-entry enable", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	nodeRef := fs.String("node", "", "Entry node name or ID")
	ifaces := fs.String("client-ifaces", "awg0", "Comma-separated client AWG interfaces")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia smart-entry enable -node <name|id> [-client-ifaces awg-clients]")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, svc, err := openFleetCLI(ctx, *dataDir)
	if err != nil {
		p.Err("%v", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	node, err := findNodeByRef(ctx, db, *nodeRef)
	if err != nil {
		p.Err("node %q: %v", *nodeRef, err)
		return 1
	}
	pol := svc.GetSmartEntryPolicy(ctx, node.ID)
	if pol == nil {
		pol = fleet.DefaultSmartEntryPolicy()
	}
	pol.Enabled = true
	pol.ClientIfaces = nil
	for part := range strings.SplitSeq(*ifaces, ",") {
		if s := strings.TrimSpace(part); s != "" {
			pol.ClientIfaces = append(pol.ClientIfaces, s)
		}
	}
	_, gen, err := svc.SaveSmartEntryPolicy(ctx, node.ID, pol)
	if err != nil {
		p.Err("enable smart-entry failed: %v", err)
		return 1
	}
	p.OK("Smart Entry enabled on %s (lists=%d, rev %d)", node.Name, len(pol.EnabledLists), gen)
	return 0
}

func runSmartEntrySync(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia smart-entry sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	nodeRef := fs.String("node", "", "Entry node name or ID")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia smart-entry sync -node <name|id>")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, svc, err := openFleetCLI(ctx, *dataDir)
	if err != nil {
		p.Err("%v", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	node, err := findNodeByRef(ctx, db, *nodeRef)
	if err != nil {
		p.Err("node %q: %v", *nodeRef, err)
		return 1
	}
	pol := svc.GetSmartEntryPolicy(ctx, node.ID)
	if pol == nil {
		pol = fleet.DefaultSmartEntryPolicy()
	}
	pol.SyncNonce = uuid.NewString()
	_, gen, err := svc.SaveSmartEntryPolicy(ctx, node.ID, pol)
	if err != nil {
		p.Err("sync failed: %v", err)
		return 1
	}
	p.OK("Queued ULM sync on %s (rev %d)", node.Name, gen)
	return 0
}
