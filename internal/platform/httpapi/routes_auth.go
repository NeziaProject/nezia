// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (s *Server) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/setup/status", s.handleSetupStatus)
	mux.HandleFunc("POST /api/v1/setup/complete", s.handleSetupComplete)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/bot-otp/start", s.handleBotOTPStart)
	mux.HandleFunc("GET /api/v1/auth/bot-otp/{id}", s.handleBotOTPStatus)
	mux.HandleFunc("POST /api/v1/auth/bot-otp/exchange", s.handleBotOTPExchange)
	mux.HandleFunc("POST /api/v1/auth/logout", s.requireAdmin(s.handleLogout))
	mux.HandleFunc("GET /api/v1/auth/me", s.requireAdmin(s.handleAuthMe))
	mux.HandleFunc("PATCH /api/v1/auth/me", s.requireAdmin(s.handlePatchAuthMe))
	mux.HandleFunc("GET /api/v1/auth/sessions", s.requireAdmin(s.handleListSessions))
	mux.HandleFunc("DELETE /api/v1/auth/sessions/{id}", s.requireAdmin(s.handleDeleteSession))
	mux.HandleFunc("DELETE /api/v1/auth/sessions", s.requireAdmin(s.handleDeleteAllSessions))
	mux.HandleFunc("POST /api/v1/auth/totp/enroll", s.requireAdmin(s.handleTOTPEnroll))
	mux.HandleFunc("POST /api/v1/auth/totp/enable", s.requireAdmin(s.handleTOTPEnable))
	mux.HandleFunc("POST /api/v1/auth/totp/disable", s.requireAdmin(s.handleTOTPDisable))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": buildinfo.Version,
		"commit":  buildinfo.Commit,
	})
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.CountAdmins(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup": n == 0,
		"version":     buildinfo.Version,
	})
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("setup:"+clientIP(r), 10) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	var req struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	n, err := s.store.CountAdmins(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "setup already completed")
		return
	}
	// Validate credentials BEFORE consuming the one-time setup token so typos don't burn it (M-30).
	uname := strings.TrimSpace(req.Username)
	if len(uname) < 3 {
		writeError(w, http.StatusBadRequest, "username must be at least 3 characters")
		return
	}
	pwHash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err = s.store.ConsumeSetupToken(r.Context(), auth.HashToken(strings.TrimSpace(req.Token)), time.Now().UTC()); err != nil {
		writeDomainError(w, err)
		return
	}
	admin := &domain.AdminAccount{Username: uname, PasswordHash: pwHash}
	if err = s.store.CreateAdmin(r.Context(), admin); err != nil {
		writeDomainError(w, err)
		return
	}
	csrf, err := s.issueSessionCookie(w, r, admin.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: admin.ID, Contour: contourWeb, Action: "setup_complete"})
	writeJSON(w, http.StatusCreated, map[string]any{"admin": admin, "csrf_token": csrf})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("login:"+clientIP(r), 10) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	admin, err := s.store.GetAdminByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	ok, err := auth.VerifyPassword(req.Password, admin.PasswordHash)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if admin.TOTPEnabled {
		secret, decErr := s.sealer.Open(admin.TOTPSecretEnc)
		if decErr != nil || !auth.VerifyTOTP(secret, req.TOTPCode, time.Now().UTC()) {
			writeError(w, http.StatusUnauthorized, "invalid totp code")
			return
		}
		scope := auth.HashToken(admin.ID + ":" + secret)
		if repErr := s.store.RecordTOTPReplay(r.Context(), scope, strings.TrimSpace(req.TOTPCode), time.Now().UTC().Add(90*time.Second)); repErr != nil {
			writeDomainError(w, repErr)
			return
		}
	}
	now := time.Now().UTC()
	admin.LastLoginAt = &now
	_ = s.store.UpdateAdmin(r.Context(), admin)

	csrf, err := s.issueSessionCookie(w, r, admin.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: admin.ID, Contour: contourWeb, Action: "login"})
	writeJSON(w, http.StatusOK, map[string]any{"admin": admin, "csrf_token": csrf})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	act := actorFrom(r.Context())
	if act.SessionID != "" {
		_ = s.store.DeleteSession(r.Context(), act.SessionID)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.SecureCookie, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	act := actorFrom(r.Context())
	admin, err := s.store.GetAdminByID(r.Context(), act.AdminID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var csrf string
	if cookie, cErr := r.Cookie(sessionCookieName); cErr == nil {
		if sess, sErr := s.store.GetSessionByTokenHash(r.Context(), auth.HashToken(cookie.Value)); sErr == nil {
			csrf = sess.CSRFToken
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"admin": admin, "csrf_token": csrf})
}

func (s *Server) issueSessionCookie(w http.ResponseWriter, r *http.Request, adminID string) (string, error) {
	rawTok, err := auth.RandomToken(32)
	if err != nil {
		return "", err
	}
	csrf, err := auth.RandomToken(24)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	sess := &domain.WebSession{
		AdminID:   adminID,
		TokenHash: auth.HashToken(rawTok),
		CSRFToken: csrf,
		IPAddress: clientIP(r),
		UserAgent: r.UserAgent(),
		ExpiresAt: now.Add(7 * 24 * time.Hour),
		LastSeen:  now,
	}
	if createErr := s.store.CreateSession(r.Context(), sess); createErr != nil {
		return "", createErr
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: rawTok, Path: "/",
		Expires: sess.ExpiresAt, HttpOnly: true, Secure: s.cfg.SecureCookie,
		SameSite: http.SameSiteStrictMode,
	})
	return csrf, nil
}
