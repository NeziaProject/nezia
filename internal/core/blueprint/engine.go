// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package blueprint

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// Engine computes deterministic plans and idempotently applies declarative Blueprints.
type Engine struct {
	Store store.Store
	Fleet *fleet.Service
}

// Plan computes the diff between bp and the live Control Plane state without mutating anything.
func (e *Engine) Plan(ctx context.Context, bp *Blueprint) (*PlanResult, error) {
	if bp == nil {
		return nil, fmt.Errorf("%w: blueprint is required", domain.ErrInvalidInput)
	}
	res := &PlanResult{Scenario: bp.Scenario, Steps: make([]PlanStep, 0)}
	add := func(action, target, kind, detail string) {
		res.Steps = append(res.Steps, PlanStep{Action: action, Target: target, Kind: kind, Detail: detail})
		switch action {
		case "create":
			res.Summary.Create++
		case "update":
			res.Summary.Update++
		case "noop":
			res.Summary.Noop++
		case "warn":
			res.Summary.Warn++
		}
	}

	nodesByName, err := e.loadNodeMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	for i := range bp.Nodes {
		nb := &bp.Nodes[i]
		n, ok := nodesByName[strings.ToLower(strings.TrimSpace(nb.Name))]
		if !ok {
			add("warn", nb.Name, "node", "node not enrolled yet — enrol it first before applying blueprint")
			continue
		}
		e.planNode(ctx, n, nb, add)
	}
	for i := range bp.Links {
		lb := &bp.Links[i]
		fromNode, okFrom := nodesByName[strings.ToLower(strings.TrimSpace(lb.From))]
		toNode, okTo := nodesByName[strings.ToLower(strings.TrimSpace(lb.To))]
		target := lb.From + " -> " + lb.To
		if !okFrom || !okTo {
			add("warn", target, "link", "both source and target nodes must be enrolled first")
			continue
		}
		if fromNode.ID == toNode.ID {
			add("warn", target, "link", "self-link is not allowed (source and target node are identical)")
			continue
		}
		pol := e.Fleet.GetUplinksPolicy(ctx, fromNode.ID)
		alreadyLinked := false
		if pol != nil {
			for j := range pol.Uplinks {
				if pol.Uplinks[j].ExitNodeID == toNode.ID {
					alreadyLinked = true
					break
				}
			}
		}
		if alreadyLinked {
			add("noop", target, "link", "uplink to target node already configured")
		} else {
			add("create", target, "link", fmt.Sprintf("link %s -> %s (role=%s)", fromNode.Name, toNode.Name, defaultRole(lb.Role)))
		}
	}
	return res, nil
}

func (e *Engine) planNode(ctx context.Context, n *domain.Node, nb *NodeBlueprint, add func(string, string, string, string)) {
	if nb.Role != "" && string(n.Role) != strings.ToLower(strings.TrimSpace(nb.Role)) {
		add("update", n.Name, "node_role", fmt.Sprintf("role %s -> %s", n.Role, nb.Role))
	} else if nb.Role != "" {
		add("noop", n.Name, "node_role", "role already "+string(n.Role))
	}
	if nb.Harden {
		if n.HardeningProfile == "enforce-d47" || n.HardeningProfile == "docker-safe" {
			add("noop", n.Name, "hardening", "D-47 hardening already enabled ("+n.HardeningProfile+")")
		} else {
			add("update", n.Name, "hardening", "enable D-47 baseline hardening")
		}
	}
	ifaces, ifErr := e.Store.ListNodeInterfaces(ctx, n.ID)
	if ifErr != nil {
		add("warn", n.Name, "interface", "failed to inspect node interfaces: "+ifErr.Error())
		return
	}
	ifaceByName := make(map[string]*domain.NodeInterface, len(ifaces))
	for i := range ifaces {
		ifaceByName[ifaces[i].Name] = &ifaces[i]
	}
	for _, ib := range nb.Interfaces {
		cur, exists := ifaceByName[ib.Name]
		tgt := n.Name + "/" + ib.Name
		if !exists {
			add("warn", tgt, "interface", "interface does not exist yet on node (deploy via setup-awg first)")
			continue
		}
		changed := false
		if ib.NetworkRole != "" && ifaceNetworkRole(cur.ClientParams) != ib.NetworkRole {
			changed = true
		}
		if len(ib.StealthACL) > 0 {
			wantACL, aclErr := fleet.NormalizeAllowedSources(ib.StealthACL)
			if aclErr != nil {
				add("warn", tgt, "interface", "invalid stealth_acl: "+aclErr.Error())
				continue
			}
			if !slices.Equal(cur.AllowedSources, wantACL) {
				changed = true
			}
		}
		if changed {
			add("update", tgt, "interface", fmt.Sprintf("sync role=%s stealth_acl=%v", ib.NetworkRole, ib.StealthACL))
		} else {
			add("noop", tgt, "interface", "interface role & Stealth ACL match")
		}
	}
	if nb.Mesh != nil {
		cur := e.Fleet.GetMeshPolicy(ctx, n.ID)
		if meshMatches(cur, nb.Mesh) {
			add("noop", n.Name, "mesh", "nezia_mesh policy matches")
		} else {
			add("update", n.Name, "mesh", fmt.Sprintf("sync nezia_mesh (mss=%v, p2p=%d, bridges=%d)", nb.Mesh.MSSClamping, len(nb.Mesh.P2PIfaces), len(nb.Mesh.Bridges)))
		}
	}
	if nb.SmartEntry != nil {
		cur := e.Fleet.GetSmartEntryPolicy(ctx, n.ID)
		if smartEntryMatches(cur, nb.SmartEntry) {
			add("noop", n.Name, "smart_entry", "Smart Entry policy matches")
		} else {
			add("update", n.Name, "smart_entry", fmt.Sprintf("sync Smart Entry (enabled=%v, dot=%v, aaaa=%v)", nb.SmartEntry.Enabled, nb.SmartEntry.BlockDoT, nb.SmartEntry.BlockVPNAAAA))
		}
	}
}
