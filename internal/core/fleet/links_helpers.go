// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Service) queueTargetInfraIface(
	ctx context.Context,
	fromNode, toNode *domain.Node,
	role, preset string,
	autoACL bool,
	existing []domain.NodeInterface,
) (*LinkResult, error) {
	usedPorts := make([]int, 0, len(existing))
	usedNames := make(map[string]bool, len(existing))
	usedSubnets := make(map[string]bool, len(existing))
	for i := range existing {
		if existing[i].ListenPort > 0 {
			usedPorts = append(usedPorts, existing[i].ListenPort)
		}
		usedNames[existing[i].Name] = true
		usedSubnets[existing[i].SubnetPrefix] = true
	}
	ifaceName := "awg-bak"
	if usedNames[ifaceName] {
		ifaceName = fmt.Sprintf("awg-l%d", len(existing)+1)
	}
	subnet := "10.9.90"
	for oct := 90; oct < 240; oct++ {
		cand := fmt.Sprintf("10.9.%d", oct)
		if !usedSubnets[cand] {
			subnet = cand
			break
		}
	}
	listenPort := vpn.RandomAWGPort(usedPorts)
	i1Mode := strings.ToLower(strings.TrimSpace(preset))
	if i1Mode == "" {
		i1Mode = "dtls"
	}
	if i1Mode == "quic" && !slices.Contains(usedPorts, 443) {
		listenPort = 443
	}
	eng := "kernel"
	if toNode.Engine == domain.EngineUserspace {
		eng = "userspace"
	}
	plan, err := vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
		Mode:          "parallel",
		Engine:        eng,
		InterfaceName: ifaceName,
		ListenPort:    listenPort,
		SubnetPrefix:  subnet,
		I1:            i1Mode,
	})
	if err != nil {
		return nil, err
	}
	spec := &AWGSetupSpec{
		RequestID:     uuid.NewString(),
		Mode:          plan.Mode,
		Engine:        plan.Engine,
		InterfaceName: plan.InterfaceName,
		ListenPort:    plan.ListenPort,
		SubnetPrefix:  plan.SubnetPrefix,
		I1:            plan.I1,
		TargetGen:     toNode.DesiredGeneration + 1,
	}
	rawSpec, _ := json.Marshal(spec)
	if upErr := s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupSettingKey(toNode.ID), Value: string(rawSpec)}); upErr != nil {
		return nil, upErr
	}
	aclQueued := false
	if autoACL {
		if srcIP := extractHost(fromNode.Endpoint); srcIP != "" {
			if norm, nErr := NormalizeAllowedSources([]string{srcIP}); nErr == nil && len(norm) > 0 {
				rawACL, _ := json.Marshal(norm)
				_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: PendingInterfaceACLKey(toNode.ID, ifaceName), Value: string(rawACL)})
				aclQueued = true
			}
		}
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, toNode.ID)
	if err != nil {
		return nil, err
	}
	if gen != spec.TargetGen {
		spec.TargetGen = gen
		if updated, mErr := json.Marshal(spec); mErr == nil {
			_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupSettingKey(toNode.ID), Value: string(updated)})
		}
	}
	return &LinkResult{
		Status:             "provisioning_target_iface",
		Role:               role,
		FromNode:           fromNode.Name,
		ToNode:             toNode.Name,
		TargetIface:        ifaceName,
		TargetDesiredGen:   gen,
		ExitACLAutoUpdated: aclQueued,
		Message:            fmt.Sprintf("Queued isolated infra interface %s (:%d/udp, %s) on %s; re-run fleet link once agent reports it up", ifaceName, listenPort, i1Mode, toNode.Name),
	}, nil
}

func (s *Service) createMeshLink(ctx context.Context, in *LinkInput) (*LinkResult, error) {
	node, err := s.resolveNodeByRef(ctx, in.FromNode)
	if err != nil {
		return nil, fmt.Errorf("from_node %q: %w", in.FromNode, err)
	}
	fromIf := strings.TrimSpace(in.FromIface)
	toIf := strings.TrimSpace(in.ToIface)
	if fromIf == "" || toIf == "" {
		return nil, fmt.Errorf("%w: role=mesh requires from_iface and to_iface", domain.ErrInvalidInput)
	}
	pol := s.GetMeshPolicy(ctx, node.ID)
	if pol == nil {
		pol = &MeshPolicy{}
	}
	pol.MSSClamping = true
	exists := false
	for i := range pol.Bridges {
		if pol.Bridges[i].FromIface == fromIf && pol.Bridges[i].ToIface == toIf {
			pol.Bridges[i].DestCIDRs = in.DestCIDRs
			exists = true
			break
		}
	}
	if !exists {
		pol.Bridges = append(pol.Bridges, MeshRule{FromIface: fromIf, ToIface: toIf, DestCIDRs: in.DestCIDRs})
	}
	rawMesh, err := json.Marshal(pol)
	if err != nil {
		return nil, err
	}
	if uErr := s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: MeshPolicySettingKey(node.ID), Value: string(rawMesh)}); uErr != nil {
		return nil, uErr
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	return &LinkResult{
		Status:          "mesh_configured",
		Role:            "mesh",
		FromNode:        node.Name,
		ToNode:          node.Name,
		TargetIface:     toIf,
		EntryDesiredGen: gen,
		Message:         fmt.Sprintf("Configured nezia_mesh bridge %s -> %s on %s (rules=%d, mss_clamping=%v)", fromIf, toIf, node.Name, len(pol.Bridges), pol.MSSClamping),
	}, nil
}

func (s *Service) resolveNodeByRef(ctx context.Context, ref string) (*domain.Node, error) {
	clean := strings.TrimSpace(ref)
	if clean == "" {
		return nil, fmt.Errorf("%w: node reference is required", domain.ErrInvalidInput)
	}
	if n, err := s.Store.GetNodeByID(ctx, clean); err == nil {
		return n, nil
	}
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		if strings.EqualFold(nodes[i].Name, clean) {
			return &nodes[i], nil
		}
	}
	return nil, domain.ErrNotFound
}

func pickTargetExitIface(ifaces []domain.NodeInterface, requested string) (name string, isInfra bool) {
	req := strings.TrimSpace(requested)
	var fallback string
	for i := range ifaces {
		ni := &ifaces[i]
		if ni.Protocol != domain.ProtocolAWG {
			continue
		}
		var meta struct {
			NetworkRole string `json:"network_role"`
		}
		_ = json.Unmarshal(ni.ClientParams, &meta)
		infra := strings.EqualFold(strings.TrimSpace(meta.NetworkRole), "infra")
		if req != "" && ni.Name == req {
			return ni.Name, infra
		}
		if req == "" && infra {
			return ni.Name, true
		}
		if fallback == "" {
			fallback = ni.Name
		}
	}
	if req != "" {
		return req, false
	}
	return fallback, false
}

func (s *Service) ensureInfraInterfaceACL(ctx context.Context, nodeID, ifaceName, rawIP string) (bool, error) {
	ifaces, err := s.Store.ListNodeInterfaces(ctx, nodeID)
	if err != nil {
		return false, err
	}
	for i := range ifaces {
		if ifaces[i].Name != ifaceName {
			continue
		}
		merged, mErr := NormalizeAllowedSources(append(append([]string(nil), ifaces[i].AllowedSources...), rawIP))
		if mErr != nil {
			return false, mErr
		}
		ifaces[i].AllowedSources = merged
		if upErr := s.Store.UpsertNodeInterface(ctx, &ifaces[i]); upErr != nil {
			return false, upErr
		}
		_, err = s.Store.BumpNodeGeneration(ctx, nodeID)
		return true, err
	}
	return false, nil
}
