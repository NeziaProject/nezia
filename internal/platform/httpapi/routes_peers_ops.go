// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) handleClientApps(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"apps":              vpn.RecommendedClientApps(),
		"share_text_ru":     vpn.FormatClientAppsShareText("ru"),
		"share_text_en":     vpn.FormatClientAppsShareText("en"),
		"protocol_profiles": vpn.KnownProtocolProfiles(),
	})
}

func (s *Server) handleGetPeer(w http.ResponseWriter, r *http.Request) {
	peer, err := s.store.GetPeerByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	month := resolveTrafficMonth(r.URL.Query().Get("month"))
	if monthly, mErr := s.store.ListPeerMonthlyTraffic(r.Context(), month); mErr == nil {
		if t, ok := monthly[peer.ID]; ok {
			peer.MonthRx = t.RxBytes
			peer.MonthTx = t.TxBytes
		}
	}
	if node, nErr := s.store.GetNodeByID(r.Context(), peer.NodeID); nErr == nil {
		peer.NodeName = node.Name
		if vpn.IsPeerConfigStale(peer, node) {
			peer.ConfigStale = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"peer":            peer,
		"month":           month,
		"vpn_uri":         peer.VPNURI,
		"has_conf":        peer.RawConf != "",
		"has_double_dash": vpn.HasIOSDoubleDash(peer.VPNURI),
		"qr_allowed":      vpn.FitsSingleQR(peer.VPNURI),
	})
}

func (s *Server) handlePatchPeer(w http.ResponseWriter, r *http.Request) {
	peer, err := s.store.GetPeerByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Status      *string `json:"status"`
		DeviceType  *string `json:"device_type"`
		RoutedCIDRs *string `json:"routed_cidrs"`
		ExpiresAt   *string `json:"expires_at"`
		ExtendDays  *int    `json:"extend_days"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	needReconcile := false
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		peer.Name = strings.TrimSpace(*req.Name)
	}
	if req.DeviceType != nil {
		dt := domain.DeviceType(strings.ToLower(strings.TrimSpace(*req.DeviceType)))
		if dt != domain.DeviceStandard && dt != domain.DeviceRouter && dt != domain.DeviceInfra {
			writeError(w, http.StatusBadRequest, "device_type must be standard, router, or infra")
			return
		}
		peer.DeviceType = dt
	}
	if req.Status != nil {
		peer.Status = domain.PeerStatus(*req.Status)
		needReconcile = true
	}
	if req.RoutedCIDRs != nil {
		cidrs, vErr := vpn.ValidateRoutedCIDRs(*req.RoutedCIDRs)
		if vErr != nil {
			writeDomainError(w, vErr)
			return
		}
		peer.RoutedCIDRs = cidrs
		needReconcile = true
	}
	if req.ExpiresAt != nil {
		raw := strings.TrimSpace(*req.ExpiresAt)
		if raw == "" {
			peer.ExpiresAt = nil
		} else {
			parsed, pErr := parseExpiryInput(raw)
			if pErr != nil {
				writeError(w, http.StatusBadRequest, "expires_at must be RFC3339 or YYYY-MM-DD")
				return
			}
			peer.ExpiresAt = &parsed
		}
	}
	if req.ExtendDays != nil && *req.ExtendDays > 0 {
		base := time.Now().UTC()
		if peer.ExpiresAt != nil && peer.ExpiresAt.After(base) {
			base = *peer.ExpiresAt
		}
		next := base.AddDate(0, 0, *req.ExtendDays)
		peer.ExpiresAt = &next
	}
	if err = s.store.UpdatePeer(r.Context(), peer); err != nil {
		writeDomainError(w, err)
		return
	}
	if needReconcile {
		_, _ = s.store.BumpNodeGeneration(r.Context(), peer.NodeID)
	}
	writeJSON(w, http.StatusOK, peer)
}

func parseExpiryInput(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC().Add(23*time.Hour + 59*time.Minute), nil
}

func (s *Server) handleDeletePeer(w http.ResponseWriter, r *http.Request) {
	peer, err := s.store.GetPeerByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if err = s.store.DeletePeer(r.Context(), peer.ID); err != nil {
		writeDomainError(w, err)
		return
	}
	_, _ = s.store.BumpNodeGeneration(r.Context(), peer.NodeID)
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "delete_peer", TargetID: peer.ID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDownloadPeerConf(w http.ResponseWriter, r *http.Request) {
	peer, err := s.store.GetPeerByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if peer.RawConf == "" {
		writeError(w, http.StatusUnprocessableEntity, "adopted peer has no downloadable client key")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="nezia.conf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(peer.RawConf))
}

func (s *Server) handleReissuePeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"` // rerender | rotate_keys
	}
	_ = decodeJSON(r, &req)
	res, err := s.fleet.ReissuePeer(
		r.Context(),
		r.PathValue("id"),
		vpn.MigrationStrategy(strings.TrimSpace(req.Mode)),
		actorFrom(r.Context()).AdminID,
		contourWeb,
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"peer":            res.Peer,
		"vpn_uri":         res.VPNURI,
		"has_conf":        res.HasConf,
		"has_double_dash": res.HasDoubleDash,
		"qr_allowed":      res.QRAllowed,
	})
}

func (s *Server) handleTransferPeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID         string `json:"user_id"`
		TelegramID     *int64 `json:"telegram_id"`
		NotifyTelegram bool   `json:"notify_telegram"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid transfer body")
		return
	}
	peer, target, err := s.fleet.TransferPeer(
		r.Context(),
		r.PathValue("id"),
		req.UserID,
		req.TelegramID,
		actorFrom(r.Context()).AdminID,
		contourWeb,
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	notified := false
	if req.NotifyTelegram && s.onPeerDeliver != nil && target != nil && target.TelegramID != nil {
		notified = true
		go s.onPeerDeliver(context.WithoutCancel(r.Context()), peer, target)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"peer":     peer,
		"user":     target,
		"notified": notified,
	})
}

func (s *Server) handleMigrateNodeConfigs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	_ = decodeJSON(r, &req)
	sum, err := s.fleet.MigrateNodeConfigs(
		r.Context(),
		r.PathValue("id"),
		vpn.MigrationStrategy(strings.TrimSpace(req.Mode)),
		actorFrom(r.Context()).AdminID,
		contourWeb,
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}
