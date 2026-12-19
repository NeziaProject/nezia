// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
)

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessionsByAdmin(r.Context(), actorFrom(r.Context()).AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "current_id": actorFrom(r.Context()).SessionID})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSession(r.Context(), r.PathValue("id")); err != nil {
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
	admin.TOTPSecretEnc = sealed
	admin.TOTPEnabled = false
	if err = s.store.UpdateAdmin(r.Context(), admin); err != nil {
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
	secret, err := s.sealer.Open(admin.TOTPSecretEnc)
	if err != nil || !auth.VerifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeError(w, http.StatusBadRequest, "invalid totp code")
		return
	}
	admin.TOTPEnabled = true
	if err = s.store.UpdateAdmin(r.Context(), admin); err != nil {
		writeDomainError(w, err)
		return
	}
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
