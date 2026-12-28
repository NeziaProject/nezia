// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// CreateInviteInput configures a new shareable VPN onboarding invite.
type CreateInviteInput struct {
	Label             string
	NodeID            string
	InterfaceName     string
	DeviceType        domain.DeviceType
	TunnelMode        string
	PeerExpiryDays    int
	MaxUses           int // 0 = unlimited, >0 = capped
	MaxConfigsPerUser *int
	ExpiresInHours    int // 0 = never expires
	ActorID           string
	Contour           string
}

// RedeemInviteResult summarizes an invite claim and the resulting VPN peer.
type RedeemInviteResult struct {
	Invite          *domain.Invite
	Peer            *domain.Peer
	Provision       *ProvisionResult
	AlreadyRedeemed bool
}

// CreateInvite generates a cryptographic short invite code and persists it.
func (s *Service) CreateInvite(ctx context.Context, in *CreateInviteInput) (*domain.Invite, error) {
	if in == nil {
		return nil, domain.ErrInvalidInput
	}
	if in.MaxUses < 0 || in.PeerExpiryDays < 0 || in.ExpiresInHours < 0 {
		return nil, fmt.Errorf("%w: negative invite limit", domain.ErrInvalidInput)
	}
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID != "" {
		if _, err := s.Store.GetNodeByID(ctx, nodeID); err != nil {
			return nil, err
		}
	}
	code, err := auth.RandomToken(16)
	if err != nil {
		return nil, fmt.Errorf("generate invite code: %w", err)
	}
	devType := domain.DeviceStandard
	if in.DeviceType == domain.DeviceRouter {
		devType = domain.DeviceRouter
	}
	tunnelMode := "full"
	if strings.EqualFold(strings.TrimSpace(in.TunnelMode), "split") {
		tunnelMode = "split"
	}
	var exp *time.Time
	if in.ExpiresInHours > 0 {
		t := time.Now().UTC().Add(time.Duration(in.ExpiresInHours) * time.Hour)
		exp = &t
	}
	inv := &domain.Invite{
		Code:              code,
		Label:             strings.TrimSpace(in.Label),
		NodeID:            nodeID,
		InterfaceName:     strings.TrimSpace(in.InterfaceName),
		DeviceType:        devType,
		TunnelMode:        tunnelMode,
		PeerExpiryDays:    in.PeerExpiryDays,
		MaxUses:           in.MaxUses,
		MaxConfigsPerUser: in.MaxConfigsPerUser,
		ExpiresAt:         exp,
		CreatedBy:         in.ActorID,
	}
	if err := s.Store.CreateInvite(ctx, inv); err != nil {
		return nil, err
	}
	contour := strings.TrimSpace(in.Contour)
	if contour == "" {
		contour = "web"
	}
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  in.ActorID,
		Contour:  contour,
		Action:   "create_invite",
		TargetID: inv.ID,
	})
	return inv, nil
}

// RedeemInvite validates code, claims a slot atomically, and provisions a peer for user.
// Repeated redemptions by the same user return the already-issued peer idempotently.
func (s *Service) RedeemInvite(ctx context.Context, code string, user *domain.User, peerName, contour string) (*RedeemInviteResult, error) {
	code = strings.TrimSpace(code)
	if code == "" || user == nil || user.ID == "" {
		return nil, domain.ErrInvalidInput
	}
	// Serialize concurrent redemptions to prevent TOCTOU double-provisioning (H-17).
	s.inviteMu.Lock()
	defer s.inviteMu.Unlock()

	inv, err := s.Store.GetInviteByCode(ctx, code)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrInviteInvalid
		}
		return nil, err
	}
	// Idempotent re-redemption by the same user does not burn another slot.
	// If the previously issued peer was deleted, refuse re-issuance instead of minting a fresh peer (H-17).
	if existing, fErr := s.Store.FindRedemptionByInviteUser(ctx, inv.ID, user.ID); fErr == nil && existing != nil {
		if existing.PeerID != "" {
			if peer, pErr := s.Store.GetPeerByID(ctx, existing.PeerID); pErr == nil && peer != nil {
				return &RedeemInviteResult{
					Invite:          inv,
					Peer:            peer,
					AlreadyRedeemed: true,
				}, nil
			}
		}
		return nil, domain.ErrInviteExhausted
	}

	now := time.Now().UTC()
	if inv.RevokedAt != nil || (inv.ExpiresAt != nil && !inv.ExpiresAt.After(now)) {
		return nil, domain.ErrInviteInvalid
	}
	if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
		return nil, domain.ErrInviteExhausted
	}
	if user.MaxConfigs != nil && *user.MaxConfigs > 0 {
		if existingPeers, _, lErr := s.Store.ListPeers(ctx, &store.PeerFilter{UserID: user.ID, Limit: -1}); lErr == nil {
			activeCnt := 0
			for i := range existingPeers {
				if existingPeers[i].Status == domain.PeerStatusActive || existingPeers[i].Status == domain.PeerStatusProvisioning {
					activeCnt++
				}
			}
			if activeCnt >= *user.MaxConfigs {
				return nil, fmt.Errorf("%w: user reached max_configs limit (%d)", domain.ErrInvalidInput, *user.MaxConfigs)
			}
		}
	}

	if claimErr := s.Store.TryClaimInviteSlot(ctx, inv.ID, now); claimErr != nil {
		return nil, claimErr
	}

	if inv.MaxConfigsPerUser != nil && user.MaxConfigs == nil {
		limit := *inv.MaxConfigsPerUser
		user.MaxConfigs = &limit
		_ = s.Store.UpdateUser(ctx, user)
	}

	name := strings.TrimSpace(peerName)
	if name == "" {
		name = defaultInvitePeerName(user)
	}
	if contour == "" {
		contour = "invite"
	}
	prov, err := s.ProvisionPeer(ctx, &ProvisionInput{
		UserID:        user.ID,
		NodeID:        inv.NodeID,
		InterfaceName: inv.InterfaceName,
		Name:          name,
		DeviceType:    inv.DeviceType,
		TunnelMode:    inv.TunnelMode,
		ExpiryDays:    inv.PeerExpiryDays,
		ActorID:       user.ID,
		Contour:       contour,
	})
	if err != nil {
		_ = s.Store.ReleaseInviteSlot(ctx, inv.ID)
		return nil, err
	}

	inv.UsedCount++
	_ = s.Store.RecordInviteRedemption(ctx, &domain.InviteRedemption{
		InviteID:   inv.ID,
		UserID:     user.ID,
		PeerID:     prov.Peer.ID,
		RedeemedAt: now,
	})
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  user.ID,
		Contour:  contour,
		Action:   "redeem_invite",
		TargetID: inv.ID,
	})

	label := inv.Label
	if label == "" {
		label = inv.Code
	}
	userLabel := userDisplayLabel(user)
	s.emit(&plugins.Event{
		Type:     "invite.redeemed",
		NodeID:   prov.Peer.NodeID,
		ActorID:  user.ID,
		TargetID: prov.Peer.ID,
		Message:  fmt.Sprintf("Invite %q redeemed by %s → peer %q", label, userLabel, prov.Peer.Name),
	})
	return &RedeemInviteResult{
		Invite:    inv,
		Peer:      prov.Peer,
		Provision: prov,
	}, nil
}

func defaultInvitePeerName(u *domain.User) string {
	if s := strings.TrimSpace(u.FirstName); s != "" {
		return s + " VPN"
	}
	if s := strings.TrimSpace(u.Username); s != "" {
		return s + " VPN"
	}
	return "My VPN"
}

func userDisplayLabel(u *domain.User) string {
	if s := strings.TrimSpace(u.Username); s != "" {
		return "@" + strings.TrimPrefix(s, "@")
	}
	if s := strings.TrimSpace(u.FirstName); s != "" {
		return s
	}
	if len(u.ID) > 8 {
		return u.ID[:8]
	}
	return u.ID
}
