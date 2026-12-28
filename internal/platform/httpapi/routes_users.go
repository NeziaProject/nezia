// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	users, total, err := s.store.ListUsers(r.Context(), q.Get("q"), limit, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	month := resolveTrafficMonth(q.Get("month"))
	if monthly, mErr := s.store.ListUserMonthlyTraffic(r.Context(), month); mErr == nil {
		for i := range users {
			if t, ok := monthly[users[i].ID]; ok {
				users[i].PeerCount = t.PeerCount
				users[i].MonthRx = t.RxBytes
				users[i].MonthTx = t.TxBytes
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "total": total, "month": month})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req domain.User
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimPrefix(strings.TrimSpace(req.Username), "@")
	req.FirstName = strings.TrimSpace(req.FirstName)
	if req.MaxConfigs != nil && *req.MaxConfigs < 0 {
		writeError(w, http.StatusBadRequest, "max_configs must be >= 0")
		return
	}
	if err := s.store.CreateUser(r.Context(), &req); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "create_user",
		TargetID: req.ID,
	})
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Username        *string `json:"username"`
		FirstName       *string `json:"first_name"`
		Language        *string `json:"language"`
		TelegramID      *int64  `json:"telegram_id"`
		ClearTelegramID bool    `json:"clear_telegram_id"`
		MaxConfigs      *int    `json:"max_configs"`
		ClearMaxConfigs bool    `json:"clear_max_configs"`
		IsAdmin         *bool   `json:"is_admin"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Username != nil {
		u.Username = strings.TrimPrefix(strings.TrimSpace(*req.Username), "@")
	}
	if req.FirstName != nil {
		u.FirstName = strings.TrimSpace(*req.FirstName)
	}
	if req.Language != nil {
		lang := strings.ToLower(strings.TrimSpace(*req.Language))
		if lang == "ru" || lang == "en" {
			u.Language = lang
		}
	}
	if req.ClearTelegramID {
		u.TelegramID = nil
	} else if req.TelegramID != nil {
		if *req.TelegramID <= 0 {
			u.TelegramID = nil
		} else {
			v := *req.TelegramID
			u.TelegramID = &v
		}
	}
	if req.ClearMaxConfigs {
		u.MaxConfigs = nil
	} else if req.MaxConfigs != nil {
		if *req.MaxConfigs < 0 {
			writeError(w, http.StatusBadRequest, "max_configs must be >= 0")
			return
		}
		if *req.MaxConfigs == 0 {
			u.MaxConfigs = nil
		} else {
			v := *req.MaxConfigs
			u.MaxConfigs = &v
		}
	}
	if req.IsAdmin != nil {
		u.IsAdmin = *req.IsAdmin
	}
	if err = s.store.UpdateUser(r.Context(), u); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "update_user",
		TargetID: u.ID,
	})
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Collect affected nodes before cascade-deleting peers so agents prune revoked keys promptly (H-26).
	affectedNodes := make(map[string]bool)
	if peers, _, err := s.store.ListPeers(r.Context(), &store.PeerFilter{UserID: id, Limit: -1}); err == nil {
		for i := range peers {
			if peers[i].NodeID != "" {
				affectedNodes[peers[i].NodeID] = true
			}
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		writeDomainError(w, err)
		return
	}
	for nodeID := range affectedNodes {
		_, _ = s.store.BumpNodeGeneration(r.Context(), nodeID)
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "delete_user",
		TargetID: id,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRotateUserAPIKey(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	raw, err := auth.RandomToken(32)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	u.APIKeyHash = auth.HashToken(raw)
	if err = s.store.UpdateUser(r.Context(), u); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "rotate_user_api_key",
		TargetID: u.ID,
	})
	writeJSON(w, http.StatusOK, map[string]string{"api_key": raw})
}
