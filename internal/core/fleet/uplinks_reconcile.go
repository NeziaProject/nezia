// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// reconcileUplinkPublicKeys completes the Zero-Trust handshake: when the Entry agent reports
// its locally generated Curve25519 PublicKey, CP registers or rotates the infra peer on the Exit node.
func (s *Service) reconcileUplinkPublicKeys(ctx context.Context, entryNode *domain.Node, rep *UplinksReport) {
	pol := s.GetUplinksPolicy(ctx, entryNode.ID)
	if pol == nil || len(pol.Uplinks) == 0 {
		return
	}
	pubByName := make(map[string]string, len(rep.Uplinks))
	for _, st := range rep.Uplinks {
		pub := strings.TrimSpace(st.PublicKey)
		if isValidWGKey(pub) {
			pubByName[st.Name] = pub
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
	if !isValidWGKey(pubKey) {
		return "", fmt.Errorf("%w: invalid entry public key", domain.ErrInvalidInput)
	}
	if existing, err := s.Store.GetPeerByNodeClientID(ctx, u.ExitNodeID, pubKey); err == nil && existing != nil {
		return existing.ID, nil
	}
	// If the Entry rotated its on-host key, update the previously registered Exit infra peer in place (C-05).
	if u.ExitPeerID != "" {
		if old, err := s.Store.GetPeerByID(ctx, u.ExitPeerID); err == nil && old != nil && old.NodeID == u.ExitNodeID {
			old.ClientID = pubKey
			old.PublicKey = pubKey
			old.PresharedKey = u.PresharedKey
			old.DeviceType = domain.DeviceInfra
			old.Status = domain.PeerStatusProvisioning
			if upErr := s.Store.UpdatePeer(ctx, old); upErr != nil {
				return "", upErr
			}
			if gen, gErr := s.Store.BumpNodeGeneration(ctx, u.ExitNodeID); gErr == nil {
				old.PendingGeneration = gen
				_ = s.Store.UpdatePeer(ctx, old)
			}
			return old.ID, nil
		}
	}
	ownerID, err := s.ensureDefaultOwner(ctx)
	if err != nil {
		return "", err
	}
	peer := &domain.Peer{
		UserID:        ownerID,
		NodeID:        u.ExitNodeID,
		InterfaceName: u.ExitIfaceName,
		Protocol:      domain.ProtocolAWG,
		ClientID:      pubKey,
		Name:          fmt.Sprintf("backbone:%s:%s", entryNode.Name, u.Name),
		Status:        domain.PeerStatusProvisioning,
		Origin:        domain.PeerOriginManaged,
		DeviceType:    domain.DeviceInfra,
		PublicKey:     pubKey,
		PresharedKey:  u.PresharedKey,
		AllowedIPs:    u.AssignedIP,
	}
	if err := s.Store.CreatePeer(ctx, peer); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			if existing, gErr := s.Store.GetPeerByNodeClientID(ctx, u.ExitNodeID, pubKey); gErr == nil && existing != nil {
				return existing.ID, nil
			}
		}
		return "", err
	}
	if gen, gErr := s.Store.BumpNodeGeneration(ctx, u.ExitNodeID); gErr == nil {
		peer.PendingGeneration = gen
		_ = s.Store.UpdatePeer(ctx, peer)
	}
	return peer.ID, nil
}

// collectPendingExitIPs scans uplinks policies across ALL fleet nodes so multiple Entry nodes
// linking to the same Exit interface never receive colliding pending IPs (C-05).
func (s *Service) collectPendingExitIPs(ctx context.Context, exitNodeID, exitIface string) []string {
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return nil
	}
	var reserved []string
	for i := range nodes {
		pol := s.GetUplinksPolicy(ctx, nodes[i].ID)
		if pol == nil {
			continue
		}
		for j := range pol.Uplinks {
			u := &pol.Uplinks[j]
			if u.ExitNodeID == exitNodeID && u.ExitIfaceName == exitIface && u.AssignedIP != "" {
				reserved = append(reserved, u.AssignedIP)
			}
		}
	}
	return reserved
}

func isValidWGKey(s string) bool {
	if s == "" || strings.ContainsAny(s, "\r\n\x00 ") {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(raw) == 32
}
