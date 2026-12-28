// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package blueprint

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

// Apply executes all planned create/update steps idempotently.
func (e *Engine) Apply(ctx context.Context, bp *Blueprint, actorID, contour string) (*ApplyResult, error) {
	plan, err := e.Plan(ctx, bp)
	if err != nil {
		return nil, err
	}
	out := &ApplyResult{Plan: plan, Results: make([]ApplyStepResult, 0)}
	record := func(target, kind string, stepErr error, okMsg string) {
		if stepErr != nil {
			out.Failed++
			out.Results = append(out.Results, ApplyStepResult{Target: target, Kind: kind, OK: false, Detail: stepErr.Error()})
			return
		}
		out.Applied++
		out.Results = append(out.Results, ApplyStepResult{Target: target, Kind: kind, OK: true, Detail: okMsg})
	}

	nodesByName, err := e.loadNodeMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	for i := range bp.Nodes {
		nb := &bp.Nodes[i]
		n, ok := nodesByName[strings.ToLower(strings.TrimSpace(nb.Name))]
		if !ok {
			continue
		}
		e.applyNode(ctx, n, nb, record)
	}
	for i := range bp.Links {
		lb := &bp.Links[i]
		fromNode, okFrom := nodesByName[strings.ToLower(strings.TrimSpace(lb.From))]
		toNode, okTo := nodesByName[strings.ToLower(strings.TrimSpace(lb.To))]
		if !okFrom || !okTo || fromNode.ID == toNode.ID {
			continue
		}
		pol := e.Fleet.GetUplinksPolicy(ctx, fromNode.ID)
		exists := false
		if pol != nil {
			for j := range pol.Uplinks {
				if pol.Uplinks[j].ExitNodeID == toNode.ID {
					exists = true
					break
				}
			}
		}
		if exists {
			continue
		}
		res, lErr := e.Fleet.CreateFleetLink(ctx, &fleet.LinkInput{
			FromNode: fromNode.ID, ToNode: toNode.ID,
			Role: defaultRole(lb.Role), Preset: lb.Preset, Priority: lb.Priority,
			AutoStealthACL: lb.AutoStealthACL, CreateInfraIface: lb.CreateInfraIface,
			ActorID: actorID, Contour: contour,
		})
		msg := ""
		if res != nil {
			msg = res.Message
		}
		record(lb.From+" -> "+lb.To, "link", lErr, msg)
	}
	return out, nil
}

func (e *Engine) applyNode(ctx context.Context, n *domain.Node, nb *NodeBlueprint, record func(string, string, error, string)) {
	nodeDirty := false
	if nb.Role != "" && string(n.Role) != strings.ToLower(strings.TrimSpace(nb.Role)) {
		n.Role = domain.NodeRole(strings.ToLower(strings.TrimSpace(nb.Role)))
		nodeDirty = true
	}
	if nb.Harden && n.HardeningProfile != "enforce-d47" && n.HardeningProfile != "docker-safe" {
		n.HardeningProfile = "enforce-d47"
		if n.Engine == domain.EngineDocker || n.SafeMerge {
			n.HardeningProfile = "docker-safe"
		}
		nodeDirty = true
	}
	if nodeDirty {
		err := e.Store.UpdateNode(ctx, n)
		if err == nil {
			_, err = e.Store.BumpNodeGeneration(ctx, n.ID)
		}
		record(n.Name, "node", err, fmt.Sprintf("updated role=%s hardening=%s", n.Role, n.HardeningProfile))
	}
	e.applyNodeInterfacesAndPolicies(ctx, n, nb, record)
}

func (e *Engine) applyNodeInterfacesAndPolicies(ctx context.Context, n *domain.Node, nb *NodeBlueprint, record func(string, string, error, string)) {
	ifaces, ifErr := e.Store.ListNodeInterfaces(ctx, n.ID)
	if ifErr != nil {
		record(n.Name, "interface", ifErr, "")
		return
	}
	ifaceByName := make(map[string]*domain.NodeInterface, len(ifaces))
	for i := range ifaces {
		ifaceByName[ifaces[i].Name] = &ifaces[i]
	}
	for _, ib := range nb.Interfaces {
		cur, exists := ifaceByName[ib.Name]
		if !exists {
			continue
		}
		dirty := false
		if ib.NetworkRole != "" && ifaceNetworkRole(cur.ClientParams) != ib.NetworkRole {
			cur.ClientParams = setIfaceNetworkRole(cur.ClientParams, ib.NetworkRole)
			dirty = true
		}
		if len(ib.StealthACL) > 0 {
			norm, aclErr := fleet.NormalizeAllowedSources(ib.StealthACL)
			if aclErr != nil {
				record(n.Name+"/"+ib.Name, "interface", aclErr, "")
				continue
			}
			if !slices.Equal(cur.AllowedSources, norm) {
				cur.AllowedSources = norm
				dirty = true
			}
		}
		if dirty {
			err := e.Store.UpsertNodeInterface(ctx, cur)
			if err == nil {
				_, err = e.Store.BumpNodeGeneration(ctx, n.ID)
			}
			record(n.Name+"/"+ib.Name, "interface", err, "updated interface role/Stealth ACL")
		}
	}
	if nb.Mesh != nil && !meshMatches(e.Fleet.GetMeshPolicy(ctx, n.ID), nb.Mesh) {
		raw, _ := json.Marshal(&fleet.MeshPolicy{MSSClamping: nb.Mesh.MSSClamping, P2PIfaces: nb.Mesh.P2PIfaces, Bridges: nb.Mesh.Bridges})
		err := e.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.MeshPolicySettingKey(n.ID), Value: string(raw)})
		if err == nil {
			_, err = e.Store.BumpNodeGeneration(ctx, n.ID)
		}
		record(n.Name, "mesh", err, "updated nezia_mesh policy")
	}
	if nb.SmartEntry != nil && !smartEntryMatches(e.Fleet.GetSmartEntryPolicy(ctx, n.ID), nb.SmartEntry) {
		pol := e.Fleet.GetSmartEntryPolicy(ctx, n.ID)
		if pol == nil {
			pol = fleet.DefaultSmartEntryPolicy()
		}
		pol.Enabled = nb.SmartEntry.Enabled
		pol.BlockDoT = nb.SmartEntry.BlockDoT
		pol.BlockVPNAAAA = nb.SmartEntry.BlockVPNAAAA
		if len(nb.SmartEntry.ClientIfaces) > 0 {
			pol.ClientIfaces = nb.SmartEntry.ClientIfaces
		}
		if len(nb.SmartEntry.Lists) > 0 {
			pol.EnabledLists = nb.SmartEntry.Lists
		}
		_, _, err := e.Fleet.SaveSmartEntryPolicy(ctx, n.ID, pol)
		record(n.Name, "smart_entry", err, "updated Smart Entry policy")
	}
}
