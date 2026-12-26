// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
)

func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users", s.requireAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", s.requireAdmin(s.handleCreateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", s.requireAdmin(s.handleDeleteUser))
	mux.HandleFunc("POST /api/v1/users/{id}/api-key", s.requireAdmin(s.handleRotateUserAPIKey))

	mux.HandleFunc("GET /api/v1/requests", s.requireAdmin(s.handleListRequests))
	mux.HandleFunc("PATCH /api/v1/requests/{id}", s.requireAdmin(s.handleUpdateRequest))

	mux.HandleFunc("GET /api/v1/tickets", s.requireAdmin(s.handleListTickets))
	mux.HandleFunc("GET /api/v1/tickets/{id}", s.requireAdmin(s.handleGetTicket))
	mux.HandleFunc("POST /api/v1/tickets/{id}/messages", s.requireAdmin(s.handleReplyTicket))
	mux.HandleFunc("PATCH /api/v1/tickets/{id}", s.requireAdmin(s.handlePatchTicket))

	mux.HandleFunc("GET /api/v1/analytics/history", s.requireAdmin(s.handleAnalyticsHistory))
	mux.HandleFunc("GET /api/v1/events", s.requireAdmin(s.handleListEvents))
	mux.HandleFunc("GET /api/v1/audit-logs", s.requireAdmin(s.handleListAuditLogs))
	mux.HandleFunc("GET /api/v1/settings", s.requireAdmin(s.handleListSettings))
	mux.HandleFunc("PUT /api/v1/settings", s.requireAdmin(s.handleUpdateSettings))
	mux.HandleFunc("GET /api/v1/settings/domain", s.requireAdmin(s.handleGetDomainSettings))
	mux.HandleFunc("POST /api/v1/settings/domain/check", s.requireAdmin(s.handleCheckDomain))
	mux.HandleFunc("POST /api/v1/settings/domain/apply", s.requireAdmin(s.handleApplyDomain))
	mux.HandleFunc("GET /api/v1/bot/status", s.requireAdmin(s.handleBotStatus))
	mux.HandleFunc("POST /api/v1/maintenance/backup", s.requireAdmin(s.handleBackupNow))
	mux.HandleFunc("GET /api/v1/maintenance/backups", s.requireAdmin(s.handleListBackups))
	mux.HandleFunc("GET /api/v1/maintenance/backups/{name}", s.requireAdmin(s.handleDownloadBackup))
	mux.HandleFunc("DELETE /api/v1/maintenance/backups/{name}", s.requireAdmin(s.handleDeleteBackup))
	mux.HandleFunc("POST /api/v1/maintenance/backup/export", s.requireAdmin(s.handleExportBackup))
	mux.HandleFunc("POST /api/v1/maintenance/backup/verify", s.requireAdmin(s.handleVerifyBackup))
	mux.HandleFunc("POST /api/v1/maintenance/backup/restore", s.requireAdmin(s.handleRestoreBackup))
	mux.HandleFunc("GET /api/v1/maintenance/s3", s.requireAdmin(s.handleGetS3Backup))
	mux.HandleFunc("PUT /api/v1/maintenance/s3", s.requireAdmin(s.handlePutS3Backup))
	mux.HandleFunc("POST /api/v1/maintenance/s3/test", s.requireAdmin(s.handleTestS3Backup))
	mux.HandleFunc("POST /api/v1/maintenance/s3/upload", s.requireAdmin(s.handleUploadS3Backup))
	mux.HandleFunc("GET /api/v1/system/updates", s.requireAdmin(s.handleSystemUpdates))
	mux.HandleFunc("POST /api/v1/system/updates/check", s.requireAdmin(s.handleSystemUpdatesCheck))
	mux.HandleFunc("POST /api/v1/system/updates/upgrade-control-plane", s.requireAdmin(s.handleUpgradeControlPlane))
}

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
	if err := s.store.CreateUser(r.Context(), &req); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteUser(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]string{"api_key": raw})
}

func (s *Server) handleListRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	reqs, err := s.store.ListRequests(r.Context(), domain.RequestStatus(q.Get("status")), limit, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

func (s *Server) handleUpdateRequest(w http.ResponseWriter, r *http.Request) {
	vr, err := s.store.GetRequestByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	vr.Status = domain.RequestStatus(req.Status)
	vr.Reason = req.Reason
	adm := actorFrom(r.Context()).AdminID
	vr.ProcessedBy = &adm
	if err = s.store.UpdateRequest(r.Context(), vr); err != nil {
		writeDomainError(w, err)
		return
	}
	if s.bus != nil {
		s.bus.Publish(&plugins.Event{
			Type:     "request.updated",
			ActorID:  adm,
			TargetID: vr.ID,
			Message:  string(vr.Status),
		})
	}
	writeJSON(w, http.StatusOK, vr)
}

func (s *Server) handleListTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	tks, err := s.store.ListTickets(r.Context(), q.Get("user_id"), domain.TicketStatus(q.Get("status")), limit, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": tks})
}

func (s *Server) handleGetTicket(w http.ResponseWriter, r *http.Request) {
	tk, err := s.store.GetTicketByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tk)
}

func (s *Server) handleReplyTicket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Body) == "" {
		writeError(w, http.StatusBadRequest, "message body required")
		return
	}
	msg := &domain.TicketMessage{TicketID: r.PathValue("id"), Sender: "admin", Body: strings.TrimSpace(req.Body)}
	if err := s.store.AddTicketMessage(r.Context(), msg); err != nil {
		writeDomainError(w, err)
		return
	}
	if s.bus != nil {
		s.bus.Publish(&plugins.Event{
			Type:     "ticket.replied",
			ActorID:  actorFrom(r.Context()).AdminID,
			TargetID: msg.TicketID,
			Message:  msg.Body,
		})
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (s *Server) handlePatchTicket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.UpdateTicketStatus(r.Context(), r.PathValue("id"), domain.TicketStatus(req.Status)); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
