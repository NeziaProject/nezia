// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
)

func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users", s.requireAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", s.requireAdmin(s.handleCreateUser))
	mux.HandleFunc("PATCH /api/v1/users/{id}", s.requireAdmin(s.handlePatchUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", s.requireAdmin(s.handleDeleteUser))
	mux.HandleFunc("POST /api/v1/users/{id}/api-key", s.requireAdmin(s.handleRotateUserAPIKey))

	mux.HandleFunc("GET /api/v1/invites", s.requireAdmin(s.handleListInvites))
	mux.HandleFunc("POST /api/v1/invites", s.requireAdmin(s.handleCreateInvite))
	mux.HandleFunc("GET /api/v1/invites/{id}/redemptions", s.requireAdmin(s.handleListInviteRedemptions))
	mux.HandleFunc("POST /api/v1/invites/{id}/revoke", s.requireAdmin(s.handleRevokeInvite))
	mux.HandleFunc("DELETE /api/v1/invites/{id}", s.requireAdmin(s.handleDeleteInvite))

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
	mux.HandleFunc("GET /api/v1/settings/mtls", s.requireAdmin(s.handleGetMTLSSettings))
	mux.HandleFunc("PUT /api/v1/settings/mtls", s.requireAdmin(s.handlePutMTLSSettings))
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
	mux.HandleFunc("POST /api/v1/tools/cps-generate", s.requireAdmin(s.handleGenerateCPS))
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
		NodeID string `json:"node_id"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	nextStatus := domain.RequestStatus(strings.TrimSpace(req.Status))
	if nextStatus != domain.RequestApproved && nextStatus != domain.RequestRejected {
		writeError(w, http.StatusBadRequest, "status must be approved or rejected")
		return
	}
	adm := actorFrom(r.Context()).AdminID
	var provisioned *domain.Peer
	if nextStatus == domain.RequestApproved && vr.PeerID == nil {
		name := strings.TrimSpace(vr.Label)
		if name == "" {
			name = "VPN Device"
		}
		nodeID := strings.TrimSpace(req.NodeID)
		if nodeID == "" {
			nodeID = strings.TrimSpace(vr.NodeID)
		}
		res, pErr := s.fleet.ProvisionPeer(r.Context(), &fleet.ProvisionInput{
			UserID:     vr.UserID,
			NodeID:     nodeID,
			Protocol:   vr.Protocol,
			DeviceType: vr.DeviceType,
			Name:       name,
			ActorID:    adm,
			Contour:    contourWeb,
		})
		if pErr != nil {
			writeDomainError(w, pErr)
			return
		}
		provisioned = res.Peer
		peerID := res.Peer.ID
		vr.PeerID = &peerID
	}

	vr.Status = nextStatus
	vr.Reason = strings.TrimSpace(req.Reason)
	vr.ProcessedBy = &adm
	if err = s.store.UpdateRequest(r.Context(), vr); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  adm,
		Action:   "update_request",
		TargetID: vr.ID,
	})
	if provisioned != nil && s.onPeerDeliver != nil {
		if u, uErr := s.store.GetUserByID(r.Context(), vr.UserID); uErr == nil && u.TelegramID != nil {
			go s.onPeerDeliver(context.WithoutCancel(r.Context()), provisioned, u)
		}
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
