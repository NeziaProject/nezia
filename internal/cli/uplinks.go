// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// RunUplinks implements `nezia uplinks <list|link|switch>` for Multi-Exit backbone management (F-04).
func RunUplinks(args []string, stdout, stderr io.Writer) int {
	p := NewPrinter(stdout)
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia uplinks <list|link|switch> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return runUplinksList(args[1:], p, stderr)
	case "link":
		return runUplinksLink(args[1:], p, stderr)
	case "switch":
		return runUplinksSwitch(args[1:], p, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia uplinks: unknown subcommand %q (expected list|link|switch)\n", args[0])
		return 2
	}
}

func runUplinksList(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia uplinks list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	nodeRef := fs.String("node", "", "Entry node name or ID")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia uplinks list -node <name|id> [-data-dir /var/lib/nezia]")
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
	pol := svc.GetUplinksPolicy(ctx, node.ID)
	rep := svc.GetUplinksReport(ctx, node.ID)
	p.Banner("Backbone Uplinks", node.Name)
	if pol == nil || len(pol.Uplinks) == 0 {
		p.Step("No backbone uplinks configured on %s", node.Name)
		return 0
	}
	p.KV("Mode", pol.Mode)
	if rep != nil {
		p.KV("Active Uplink", defaultStr(rep.ActiveUplink, "none (kill-switch)"))
	}
	statusByName := make(map[string]fleet.UplinkStatus)
	if rep != nil {
		for _, st := range rep.Uplinks {
			statusByName[st.Name] = st
		}
	}
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		st := statusByName[u.Name]
		state := defaultStr(st.State, "pending")
		p.KV(fmt.Sprintf("#%d %s", u.Priority, u.Name),
			fmt.Sprintf("state=%s active=%v rtt=%dms endpoint=%s", state, st.Active, st.RTTMs, defaultStr(u.ExitEndpoint, "unmanaged")))
	}
	return 0
}

func runUplinksLink(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia uplinks link", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	entryRef := fs.String("entry", "", "Entry node name or ID")
	exitRef := fs.String("exit", "", "Exit node name or ID")
	exitIface := fs.String("exit-iface", "", "Optional Exit interface name")
	name := fs.String("name", "", "Optional uplink interface name on Entry")
	prio := fs.Int("priority", 0, "Failover priority (1 = primary)")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*entryRef) == "" || strings.TrimSpace(*exitRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia uplinks link -entry <node> -exit <node> [-name awg-nl] [-priority 1]")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, svc, err := openFleetCLI(ctx, *dataDir)
	if err != nil {
		p.Err("%v", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	entryNode, err := findNodeByRef(ctx, db, *entryRef)
	if err != nil {
		p.Err("entry node %q: %v", *entryRef, err)
		return 1
	}
	exitNode, err := findNodeByRef(ctx, db, *exitRef)
	if err != nil {
		p.Err("exit node %q: %v", *exitRef, err)
		return 1
	}
	res, err := svc.LinkExitNode(ctx, &fleet.LinkExitInput{
		EntryNodeID:   entryNode.ID,
		ExitNodeID:    exitNode.ID,
		ExitIfaceName: *exitIface,
		UplinkName:    *name,
		Priority:      *prio,
		ActorID:       "cli",
		Contour:       "cli",
	})
	if err != nil {
		p.Err("link failed: %v", err)
		return 1
	}
	p.OK("Linked %s -> %s as %s (ip=%s, rev=%d, exit_acl_updated=%v)",
		entryNode.Name, exitNode.Name, res.Uplink.Name, res.Uplink.AssignedIP, res.EntryDesiredGen, res.ExitACLAutoUpdated)
	return 0
}

func runUplinksSwitch(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia uplinks switch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	nodeRef := fs.String("node", "", "Entry node name or ID")
	target := fs.String("to", "auto", "Target uplink name or 'auto'")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*nodeRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia uplinks switch -node <name|id> -to <uplink|auto>")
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
	pol := svc.GetUplinksPolicy(ctx, node.ID)
	if pol == nil || len(pol.Uplinks) == 0 {
		p.Err("no uplinks configured on %s", node.Name)
		return 1
	}
	t := strings.TrimSpace(*target)
	if strings.EqualFold(t, "auto") {
		pol.Mode = "auto"
		pol.ManualActive = ""
	} else {
		pol.Mode = "manual"
		pol.ManualActive = t
	}
	_, gen, err := svc.SaveUplinksPolicy(ctx, node.ID, pol)
	if err != nil {
		p.Err("switch failed: %v", err)
		return 1
	}
	p.OK("Switched %s uplinks to mode=%s active=%s (rev %d)", node.Name, pol.Mode, defaultStr(pol.ManualActive, "auto"), gen)
	return 0
}

func openFleetCLI(ctx context.Context, dataDir string) (*sqlite.DB, *fleet.Service, error) {
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open sqlite: %w", err)
	}
	return db, &fleet.Service{Store: db}, nil
}

func findNodeByRef(ctx context.Context, db *sqlite.DB, ref string) (*domain.Node, error) {
	if n, err := db.GetNodeByID(ctx, ref); err == nil {
		return n, nil
	}
	nodes, err := db.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		if strings.EqualFold(nodes[i].Name, strings.TrimSpace(ref)) {
			return &nodes[i], nil
		}
	}
	return nil, domain.ErrNotFound
}
