// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// MigrateSummary summarizes bulk peer config migration for one node.
type MigrateSummary struct {
	NodeID   string `json:"node_id"`
	Mode     string `json:"mode"`
	Migrated int    `json:"migrated"`
	Skipped  int    `json:"skipped"`
	Total    int    `json:"total"`
}

// ReissuePeer rebuilds a peer's client config under the node's current AWG protocol parameters.
// mode="rerender" preserves client keys (seamless); mode="rotate_keys" generates fresh X25519+PSK.
func (s *Service) ReissuePeer(ctx context.Context, peerID string, mode vpn.MigrationStrategy, actorID, contour string) (*ProvisionResult, error) {
	peer, err := s.Store.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if peer.Protocol != domain.ProtocolAWG {
		return nil, fmt.Errorf("%w: reissue currently supports AWG peers only", domain.ErrInvalidInput)
	}
	node, err := s.Store.GetNodeByID(ctx, peer.NodeID)
	if err != nil {
		return nil, err
	}
	params, _, err := s.resolveAWGParams(ctx, node, peer.InterfaceName)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		mode = vpn.MigrationRerender
	}

	var clientPriv, psk string
	needGenBump := false
	switch mode {
	case vpn.MigrationRerender:
		clientPriv = vpn.ExtractClientPrivateKey(peer.RawConf)
		if clientPriv == "" {
			return nil, fmt.Errorf("%w: peer has no stored client key; use rotate_keys mode", domain.ErrInvalidInput)
		}
		psk = peer.PresharedKey
	case vpn.MigrationRotateKeys:
		kp, kErr := vpn.GenerateKeyPair()
		if kErr != nil {
			return nil, kErr
		}
		newPSK, pErr := vpn.GenerateSymmetricKey()
		if pErr != nil {
			return nil, pErr
		}
		clientPriv = kp.PrivateKey
		psk = newPSK
		peer.ClientID = kp.PublicKey
		peer.PublicKey = kp.PublicKey
		peer.PresharedKey = newPSK
		peer.Origin = domain.PeerOriginManaged
		needGenBump = true
	default:
		return nil, fmt.Errorf("%w: unsupported migration mode %q", domain.ErrInvalidInput, mode)
	}

	// Preserve existing split-tunnel AllowedIPs when reissuing so split peers are never reset to 0.0.0.0/0 (M-04).
	if prevAllowed := extractPeerAllowedIPsFromConf(peer.RawConf); prevAllowed != "" {
		params.ClientAllowedIPs = prevAllowed
	}
	rawConf, err := vpn.RenderClientConf(&params, clientPriv, psk, peer.AllowedIPs, peer.DeviceType == domain.DeviceRouter)
	if err != nil {
		return nil, err
	}
	vpnURI, err := vpn.BuildAmneziaVPNURI(&params, rawConf, clientPriv, psk, peer.AllowedIPs, peer.Name)
	if err != nil {
		return nil, err
	}
	paramsRaw, _ := json.Marshal(&params)
	protoProfile, paramsHash := vpn.NodeParamsHash(paramsRaw)
	peer.RawConf = rawConf
	peer.VPNURI = vpnURI
	peer.ProtocolProfile = protoProfile
	peer.ParamsHash = paramsHash
	peer.ConfigStale = false

	if needGenBump {
		gen, bErr := s.Store.BumpNodeGeneration(ctx, node.ID)
		if bErr != nil {
			return nil, bErr
		}
		peer.PendingGeneration = gen
		peer.Status = domain.PeerStatusProvisioning
	}
	if uErr := s.Store.UpdatePeer(ctx, peer); uErr != nil {
		return nil, uErr
	}
	if contour == "" {
		contour = "web"
	}
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: actorID, Contour: contour, Action: "reissue_peer", TargetID: peer.ID,
	})
	s.emit(&plugins.Event{
		Type: "peer.reissued", NodeID: node.ID, ActorID: actorID, TargetID: peer.ID,
		Message: fmt.Sprintf("Peer %s reissued (%s)", peer.Name, mode),
	})
	return &ProvisionResult{
		Peer:          peer,
		VPNURI:        vpnURI,
		HasConf:       rawConf != "",
		HasDoubleDash: vpn.HasIOSDoubleDash(vpnURI),
		QRAllowed:     vpn.FitsSingleQR(vpnURI),
	}, nil
}

// MigrateNodeConfigs upgrades all stale active AWG peers on nodeID to current node protocol parameters.
func (s *Service) MigrateNodeConfigs(ctx context.Context, nodeID string, mode vpn.MigrationStrategy, actorID, contour string) (*MigrateSummary, error) {
	node, err := s.Store.GetNodeByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	_, nodeHash := vpn.NodeParamsHash(node.AWGClientParams)
	if nodeHash == "" {
		return nil, fmt.Errorf("%w: node has no AWG client parameters", domain.ErrInvalidInput)
	}
	if mode == "" {
		mode = vpn.MigrationRerender
	}
	peers, _, err := s.Store.ListPeers(ctx, &store.PeerFilter{NodeID: node.ID, Limit: -1})
	if err != nil {
		return nil, err
	}
	sum := &MigrateSummary{NodeID: node.ID, Mode: string(mode), Total: len(peers)}
	for i := range peers {
		p := &peers[i]
		if !vpn.IsPeerConfigStale(p, node) {
			sum.Skipped++
			continue
		}
		if _, rErr := s.ReissuePeer(ctx, p.ID, mode, actorID, contour); rErr != nil {
			sum.Skipped++
			continue
		}
		sum.Migrated++
	}
	return sum, nil
}

// TransferPeer reassigns peer ownership to another user (by userID or numeric telegramID)
// and revokes any active /sub links so the previous holder loses access to future updates.
func (s *Service) TransferPeer(ctx context.Context, peerID, targetUserID string, targetTelegramID *int64, actorID, contour string) (*domain.Peer, *domain.User, error) {
	peer, err := s.Store.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, nil, err
	}
	var target *domain.User
	switch {
	case strings.TrimSpace(targetUserID) != "":
		target, err = s.Store.GetUserByID(ctx, strings.TrimSpace(targetUserID))
	case targetTelegramID != nil && *targetTelegramID > 0:
		target, err = s.Store.GetUserByTelegramID(ctx, *targetTelegramID)
		if err != nil {
			tg := *targetTelegramID
			target = &domain.User{TelegramID: &tg, FirstName: fmt.Sprintf("tg_%d", tg), Language: "ru"}
			err = s.Store.CreateUser(ctx, target)
		}
	default:
		return nil, nil, fmt.Errorf("%w: user_id or telegram_id is required", domain.ErrInvalidInput)
	}
	if err != nil {
		return nil, nil, err
	}
	peer.UserID = target.ID
	if uErr := s.Store.UpdatePeer(ctx, peer); uErr != nil {
		return nil, nil, uErr
	}
	_, _ = s.Store.RevokeDeliveryTokensByPeer(ctx, peer.ID, time.Now().UTC())
	if contour == "" {
		contour = "web"
	}
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: actorID, Contour: contour, Action: "transfer_peer", TargetID: peer.ID,
	})
	s.emit(&plugins.Event{
		Type: "peer.transferred", NodeID: peer.NodeID, ActorID: actorID, TargetID: peer.ID,
		Message: fmt.Sprintf("Peer %s transferred to user %s", peer.Name, target.ID),
	})
	return peer, target, nil
}

func extractPeerAllowedIPsFromConf(conf string) string {
	inPeer := false
	for raw := range strings.SplitSeq(conf, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if strings.HasPrefix(line, "[") {
			inPeer = strings.EqualFold(line, "[Peer]")
			continue
		}
		if !inPeer {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "AllowedIPs") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
