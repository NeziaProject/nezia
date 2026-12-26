// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	invites, err := s.store.ListInvites(r.Context(), limit)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	botUser, pubBase := s.inviteLinkBases(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"invites":         invites,
		"bot_username":    botUser,
		"public_base_url": pubBase,
	})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Label             string `json:"label"`
		NodeID            string `json:"node_id"`
		InterfaceName     string `json:"interface_name"`
		DeviceType        string `json:"device_type"`
		TunnelMode        string `json:"tunnel_mode"`
		PeerExpiryDays    int    `json:"peer_expiry_days"`
		MaxUses           int    `json:"max_uses"`
		MaxConfigsPerUser *int   `json:"max_configs_per_user"`
		ExpiresInHours    int    `json:"expires_in_hours"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	inv, err := s.fleet.CreateInvite(r.Context(), &fleet.CreateInviteInput{
		Label:             req.Label,
		NodeID:            req.NodeID,
		InterfaceName:     req.InterfaceName,
		DeviceType:        domain.DeviceType(req.DeviceType),
		TunnelMode:        req.TunnelMode,
		PeerExpiryDays:    req.PeerExpiryDays,
		MaxUses:           req.MaxUses,
		MaxConfigsPerUser: req.MaxConfigsPerUser,
		ExpiresInHours:    req.ExpiresInHours,
		ActorID:           actorFrom(r.Context()).AdminID,
		Contour:           contourWeb,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	botUser, pubBase := s.inviteLinkBases(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{
		"invite":          inv,
		"bot_username":    botUser,
		"public_base_url": pubBase,
	})
}

func (s *Server) handleListInviteRedemptions(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListInviteRedemptions(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"redemptions": items})
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.RevokeInvite(r.Context(), id, time.Now().UTC()); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "revoke_invite",
		TargetID: id,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteInvite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteInvite(r.Context(), id); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "delete_invite",
		TargetID: id,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) inviteLinkBases(ctx context.Context) (botUsername, publicBaseURL string) {
	if s.botStatus != nil {
		botUsername = strings.TrimPrefix(strings.TrimSpace(s.botStatus().BotUsername), "@")
	}
	if setting, err := s.store.GetSetting(ctx, "public_base_url"); err == nil {
		publicBaseURL = strings.TrimRight(strings.TrimSpace(setting.Value), "/")
	}
	if publicBaseURL == "" && strings.TrimSpace(s.cfg.PublicDomain) != "" {
		publicBaseURL = "https://" + strings.TrimSpace(s.cfg.PublicDomain)
	}
	return botUsername, publicBaseURL
}
