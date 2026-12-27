// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// LinkExitInput describes a 1-click Zero-Trust backbone link from an Entry node to an Exit node (F-04).
type LinkExitInput struct {
	EntryNodeID   string
	ExitNodeID    string
	ExitIfaceName string
	UplinkName    string
	Priority      int
	HealthTarget  string
	ActorID       string
	Contour       string
}

// LinkExitResult summarizes the provisioned backbone link metadata.
type LinkExitResult struct {
	Uplink             UplinkSpec `json:"uplink"`
	EntryDesiredGen    int64      `json:"entry_desired_generation"`
	ExitACLAutoUpdated bool       `json:"exit_acl_auto_updated"`
}

// LinkExitNode links an Entry node to an Exit node using Zero-Trust On-Host Keygen (ADR-0005):
// no tunnel private keys are created or stored on the Control Plane.
func (s *Service) LinkExitNode(ctx context.Context, in *LinkExitInput) (*LinkExitResult, error) {
	if in == nil || strings.TrimSpace(in.EntryNodeID) == "" || strings.TrimSpace(in.ExitNodeID) == "" {
		return nil, fmt.Errorf("%w: entry_node_id and exit_node_id are required", domain.ErrInvalidInput)
	}
	if in.EntryNodeID == in.ExitNodeID {
		return nil, fmt.Errorf("%w: entry and exit nodes must be distinct", domain.ErrInvalidInput)
	}
	entryNode, err := s.Store.GetNodeByID(ctx, in.EntryNodeID)
	if err != nil {
		return nil, err
	}
	exitNode, err := s.Store.GetNodeByID(ctx, in.ExitNodeID)
	if err != nil {
		return nil, err
	}

	exitIface := strings.TrimSpace(in.ExitIfaceName)
	if exitIface == "" {
		exitIface = primaryAWGInterfaceName(exitNode.AWGServerConfig)
	}
	awgParams, paramsRaw, err := s.resolveAWGParams(ctx, exitNode, exitIface)
	if err != nil {
		return nil, fmt.Errorf("resolve exit AWG params: %w", err)
	}
	if awgParams.EndpointHost == "" || awgParams.ListenPort <= 0 || awgParams.ServerPublicKey == "" {
		return nil, fmt.Errorf("%w: exit node %s/%s lacks endpoint, listen port, or public key", domain.ErrInvalidInput, exitNode.Name, exitIface)
	}

	used, err := s.Store.ListUsedAllowedIPs(ctx, exitNode.ID, exitIface)
	if err != nil {
		return nil, err
	}
	pol := s.GetUplinksPolicy(ctx, entryNode.ID)
	if pol == nil {
		pol, _ = NormalizeUplinksPolicy(nil)
	}
	// Reserve any IPs already assigned to pending uplinks targeting this exit interface.
	for i := range pol.Uplinks {
		existing := &pol.Uplinks[i]
		if existing.ExitNodeID == exitNode.ID && existing.ExitIfaceName == exitIface && existing.AssignedIP != "" {
			used = append(used, existing.AssignedIP)
		}
	}
	assignedIP, err := vpn.AllocateClientIP(awgParams.SubnetPrefix, used)
	if err != nil {
		return nil, fmt.Errorf("allocate uplink IP on %s: %w", exitNode.Name, err)
	}
	psk, err := vpn.GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}

	uplinkName := strings.TrimSpace(in.UplinkName)
	if uplinkName == "" {
		uplinkName = defaultUplinkName(exitNode.Name, pol.Uplinks)
	}
	prio := in.Priority
	if prio <= 0 {
		prio = len(pol.Uplinks) + 1
	}
	healthTarget := strings.TrimSpace(in.HealthTarget)
	if healthTarget == "" {
		healthTarget = "1.1.1.1:443"
	}

	spec := UplinkSpec{
		Name:          uplinkName,
		ExitNodeID:    exitNode.ID,
		ExitIfaceName: exitIface,
		Priority:      prio,
		Managed:       true,
		Enabled:       true,
		HealthTarget:  healthTarget,
		AssignedIP:    assignedIP,
		ExitEndpoint:  net.JoinHostPort(awgParams.EndpointHost, strconv.Itoa(awgParams.ListenPort)),
		ExitPublicKey: awgParams.ServerPublicKey,
		PresharedKey:  psk,
		AWGParams:     paramsRaw,
	}

	pol.Enabled = true
	pol.Uplinks = append(pol.Uplinks, spec)
	_, gen, err := s.SaveUplinksPolicy(ctx, entryNode.ID, pol)
	if err != nil {
		return nil, err
	}

	// F-02 Synergy: if Exit interface uses Stealth ACL, auto-admit Entry public IP!
	aclUpdated := false
	if entryIP := extractHost(entryNode.Endpoint); entryIP != "" {
		if ok, aErr := s.AddAllowedSourceToInterface(ctx, exitNode.ID, exitIface, entryIP); aErr == nil && ok {
			aclUpdated = true
		}
	}

	_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
		NodeID: entryNode.ID, Severity: severityInfo, Kind: "uplink_linked",
		Message: fmt.Sprintf("Linked %s -> %s (%s, ip %s, exit_acl_updated=%v)", entryNode.Name, exitNode.Name, uplinkName, assignedIP, aclUpdated),
	})
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: in.ActorID, Contour: in.Contour,
		Action: "link_exit_uplink", TargetID: entryNode.ID + ":" + uplinkName,
	})
	return &LinkExitResult{
		Uplink:             spec,
		EntryDesiredGen:    gen,
		ExitACLAutoUpdated: aclUpdated,
	}, nil
}

// reconcileUplinkPublicKeys completes the Zero-Trust handshake: when the Entry agent reports
// its locally generated Curve25519 PublicKey, CP registers the infra peer on the Exit node.
func (s *Service) reconcileUplinkPublicKeys(ctx context.Context, entryNode *domain.Node, rep *UplinksReport) {
	pol := s.GetUplinksPolicy(ctx, entryNode.ID)
	if pol == nil || len(pol.Uplinks) == 0 {
		return
	}
	pubByName := make(map[string]string, len(rep.Uplinks))
	for _, st := range rep.Uplinks {
		if strings.TrimSpace(st.PublicKey) != "" {
			pubByName[st.Name] = strings.TrimSpace(st.PublicKey)
		}
	}
	changed := false
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		pub := pubByName[u.Name]
		if !u.Managed || u.ExitNodeID == "" || pub == "" {
			continue
		}
		if u.EntryPublicKey == pub && u.ExitPeerID != "" {
			continue
		}
		peerID, err := s.ensureExitInfraPeer(ctx, entryNode, u, pub)
		if err != nil {
			continue
		}
		u.EntryPublicKey = pub
		u.ExitPeerID = peerID
		changed = true
	}
	if changed {
		if raw, err := json.Marshal(pol); err == nil {
			_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{
				Key:   UplinksSettingKey(entryNode.ID),
				Value: string(raw),
			})
		}
	}
}

func (s *Service) ensureExitInfraPeer(ctx context.Context, entryNode *domain.Node, u *UplinkSpec, pubKey string) (string, error) {
	if existing, err := s.Store.GetPeerByNodeClientID(ctx, u.ExitNodeID, pubKey); err == nil && existing != nil {
		return existing.ID, nil
	}
	ownerID, err := s.ensureDefaultOwner(ctx)
	if err != nil {
		return "", err
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, u.ExitNodeID)
	if err != nil {
		return "", err
	}
	peer := &domain.Peer{
		UserID:            ownerID,
		NodeID:            u.ExitNodeID,
		InterfaceName:     u.ExitIfaceName,
		Protocol:          domain.ProtocolAWG,
		ClientID:          pubKey,
		Name:              fmt.Sprintf("backbone:%s:%s", entryNode.Name, u.Name),
		Status:            domain.PeerStatusProvisioning,
		Origin:            domain.PeerOriginManaged,
		DeviceType:        domain.DeviceRouter,
		PublicKey:         pubKey,
		PresharedKey:      u.PresharedKey,
		AllowedIPs:        u.AssignedIP,
		PendingGeneration: gen,
	}
	if err := s.Store.CreatePeer(ctx, peer); err != nil && !errors.Is(err, domain.ErrConflict) {
		return "", err
	}
	return peer.ID, nil
}

func defaultUplinkName(exitName string, existing []UplinkSpec) string {
	used := make(map[string]bool, len(existing))
	for i := range existing {
		used[existing[i].Name] = true
	}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(exitName)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	base := "awg-" + b.String()
	if base == "awg-" {
		base = "awg-exit"
	}
	base = base[:min(len(base), 13)]
	if !used[base] {
		return base
	}
	for n := 2; n < 99; n++ {
		if cand := fmt.Sprintf("%s-%d", base[:min(len(base), 12)], n); !used[cand] {
			return cand
		}
	}
	return "awg-exit-99"
}
