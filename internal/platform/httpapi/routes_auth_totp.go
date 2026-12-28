// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func totpPendingKey(adminID string) string { return "totp_pending:" + adminID }

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessionsByAdmin(r.Context(), actorFrom(r.Context()).AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "current_id": actorFrom(r.Context()).SessionID})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	actor := actorFrom(r.Context())
	targetID := r.PathValue("id")
	// Prevent cross-admin session revocation IDOR (LOW).
	sessions, err := s.store.ListSessionsByAdmin(r.Context(), actor.AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	owned := false
	for i := range sessions {
		if sessions[i].ID == targetID {
			owned = true
			break
		}
	}
	if !owned {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if err := s.store.DeleteSession(r.Context(), targetID); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteAllSessions(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSessionsByAdmin(r.Context(), actorFrom(r.Context()).AdminID); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	admin, err := s.store.GetAdminByID(r.Context(), actorFrom(r.Context()).AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	sealed, err := s.sealer.Seal(secret)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	// H-22: stage pending TOTP secret without disabling an already-active TOTP enrollment.
	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:       totpPendingKey(admin.ID),
		Value:     sealed,
		Encrypted: true,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"secret":      secret,
		"otpauth_uri": auth.OTPAuthURI("Nezia", admin.Username, secret),
	})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	admin, err := s.store.GetAdminByID(r.Context(), actorFrom(r.Context()).AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	sealed := admin.TOTPSecretEnc
	if st, sErr := s.store.GetSetting(r.Context(), totpPendingKey(admin.ID)); sErr == nil && st != nil && st.Value != "" {
		sealed = st.Value
	}
	secret, err := s.sealer.Open(sealed)
	if err != nil || !auth.VerifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeError(w, http.StatusBadRequest, "invalid totp code")
		return
	}
	admin.TOTPSecretEnc = sealed
	admin.TOTPEnabled = true
	if err = s.store.UpdateAdmin(r.Context(), admin); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: totpPendingKey(admin.ID), Value: "", Encrypted: true})
	writeJSON(w, http.StatusOK, map[string]bool{"totp_enabled": true})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	admin, err := s.store.GetAdminByID(r.Context(), actorFrom(r.Context()).AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	admin.TOTPEnabled = false
	admin.TOTPSecretEnc = ""
	if err = s.store.UpdateAdmin(r.Context(), admin); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"totp_enabled": false})
}
