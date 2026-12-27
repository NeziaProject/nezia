// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/ulm"
)

// RunSmartEntry implements `nezia smart-entry <status|enable|sync|lists>` (F-05).
func RunSmartEntry(args []string, stdout, stderr io.Writer) int {
	p := NewPrinter(stdout)
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia smart-entry <status|enable|sync|lists> [flags]")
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
	default:
		_, _ = fmt.Fprintf(stderr, "nezia smart-entry: unknown subcommand %q (expected status|enable|sync|lists)\n", args[0])
		return 2
	}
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
