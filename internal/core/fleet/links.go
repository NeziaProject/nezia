// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// LinkInput declares a one-step inter-node link (v1.12 §1).
type LinkInput struct {
	FromNode         string   `json:"from_node"`
	ToNode           string   `json:"to_node"`
	Role             string   `json:"role"` // primary-exit | backup-exit | mesh
	Preset           string   `json:"preset,omitempty"`
	Priority         int      `json:"priority,omitempty"`
	ExitIfaceName    string   `json:"exit_iface_name,omitempty"`
	UplinkName       string   `json:"uplink_name,omitempty"`
	FromIface        string   `json:"from_iface,omitempty"`
	ToIface          string   `json:"to_iface,omitempty"`
	DestCIDRs        []string `json:"dest_cidrs,omitempty"`
	AutoStealthACL   *bool    `json:"auto_stealth_acl,omitempty"`
	CreateInfraIface bool     `json:"create_infra_iface,omitempty"`
	ActorID          string   `json:"-"`
	Contour          string   `json:"-"`
}

// LinkResult describes the outcome of a one-step inter-node link operation.
type LinkResult struct {
	Status             string          `json:"status"` // linked | provisioning_target_iface | mesh_configured
	Role               string          `json:"role"`
	FromNode           string          `json:"from_node"`
	ToNode             string          `json:"to_node"`
	TargetIface        string          `json:"target_iface,omitempty"`
	TargetDesiredGen   int64           `json:"target_desired_generation,omitempty"`
	EntryDesiredGen    int64           `json:"entry_desired_generation,omitempty"`
	ExitACLAutoUpdated bool            `json:"exit_acl_auto_updated,omitempty"`
	Link               *LinkExitResult `json:"link,omitempty"`
	Message            string          `json:"message"`
}

// CreateFleetLink orchestrates a declarative inter-node link (primary-exit, backup-exit, or mesh).
func (s *Service) CreateFleetLink(ctx context.Context, in *LinkInput) (*LinkResult, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: link payload is required", domain.ErrInvalidInput)
	}
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role == "" {
		role = "backup-exit"
	}
	if role == "mesh" {
		return s.createMeshLink(ctx, in)
	}
	if role != "primary-exit" && role != "backup-exit" {
		return nil, fmt.Errorf("%w: role must be primary-exit, backup-exit, or mesh", domain.ErrInvalidInput)
	}

	fromNode, err := s.resolveNodeByRef(ctx, in.FromNode)
	if err != nil {
		return nil, fmt.Errorf("from_node %q: %w", in.FromNode, err)
	}
	toNode, err := s.resolveNodeByRef(ctx, in.ToNode)
	if err != nil {
		return nil, fmt.Errorf("to_node %q: %w", in.ToNode, err)
	}
	if fromNode.ID == toNode.ID {
		return nil, fmt.Errorf("%w: from_node and to_node must be distinct", domain.ErrInvalidInput)
	}

	autoACL := in.AutoStealthACL == nil || *in.AutoStealthACL
	ifaces, _ := s.Store.ListNodeInterfaces(ctx, toNode.ID)
	chosenIface, isInfra := pickTargetExitIface(ifaces, in.ExitIfaceName)

	if chosenIface == "" || (in.CreateInfraIface && !isInfra && strings.TrimSpace(in.ExitIfaceName) == "" && toNode.Role == domain.NodeRoleStandalone) {
		return s.queueTargetInfraIface(ctx, fromNode, toNode, role, in.Preset, autoACL, ifaces)
	}

	prio := resolveFleetLinkPriority(role, in.Priority, s.GetUplinksPolicy(ctx, fromNode.ID))
	linkRes, err := s.LinkExitNode(ctx, &LinkExitInput{
		EntryNodeID:   fromNode.ID,
		ExitNodeID:    toNode.ID,
		ExitIfaceName: chosenIface,
		UplinkName:    strings.TrimSpace(in.UplinkName),
		Priority:      prio,
		ActorID:       in.ActorID,
		Contour:       in.Contour,
	})
	if err != nil {
		return nil, err
	}

	aclUpdated := linkRes.ExitACLAutoUpdated
	if autoACL && isInfra && !aclUpdated {
		if entryIP := extractHost(fromNode.Endpoint); entryIP != "" {
			if ok, aErr := s.ensureInfraInterfaceACL(ctx, toNode.ID, chosenIface, entryIP); aErr == nil && ok {
				aclUpdated = true
				linkRes.ExitACLAutoUpdated = true
			}
		}
	}

	return &LinkResult{
		Status:             "linked",
		Role:               role,
		FromNode:           fromNode.Name,
		ToNode:             toNode.Name,
		TargetIface:        chosenIface,
		EntryDesiredGen:    linkRes.EntryDesiredGen,
		ExitACLAutoUpdated: aclUpdated,
		Link:               linkRes,
		Message:            fmt.Sprintf("Linked %s -> %s (%s/%s, priority=%d, stealth_acl=%v)", fromNode.Name, toNode.Name, chosenIface, linkRes.Uplink.Name, linkRes.Uplink.Priority, aclUpdated),
	}, nil
}

func resolveFleetLinkPriority(role string, requested int, pol *UplinksPolicy) int {
	if requested > 0 {
		return requested
	}
	if role == "primary-exit" {
		return 1
	}
	prio := 2
	if pol != nil {
		for i := range pol.Uplinks {
			if pol.Uplinks[i].Priority >= prio {
				prio = pol.Uplinks[i].Priority + 1
			}
		}
	}
	return prio
}
