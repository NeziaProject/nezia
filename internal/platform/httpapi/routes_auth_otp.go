// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

const botOTPTTL = 5 * time.Minute

func (s *Server) handleBotOTPStart(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("bototp:"+clientIP(r), 10) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Username) == "" {
		writeError(w, http.StatusBadRequest, "username is required")
		return
	}
	admin, err := s.store.GetAdminByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil || admin.TelegramID == nil || *admin.TelegramID <= 0 {
		writeError(w, http.StatusBadRequest, "telegram otp is not available for this account")
		return
	}
	code, err := generateSixDigitCode()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	now := time.Now().UTC()
	ch := &domain.BotOTPChallenge{
		CodeHash:   auth.HashToken(code),
		AdminID:    admin.ID,
		TelegramID: *admin.TelegramID,
		Status:     domain.BotOTPPending,
		IPAddress:  clientIP(r),
		UserAgent:  truncateUA(r.UserAgent()),
		ExpiresAt:  now.Add(botOTPTTL),
		CreatedAt:  now,
	}
	if err = s.store.CreateBotOTP(r.Context(), ch); err != nil {
		writeDomainError(w, err)
		return
	}
	botUser := ""
	if s.botStatus != nil {
		botUser = s.botStatus().BotUsername
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"challenge_id": ch.ID,
		"code":         code,
		"expires_at":   ch.ExpiresAt,
		"bot_username": botUser,
	})
}

func (s *Server) handleBotOTPStatus(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("bototppoll:"+clientIP(r), 60) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	ch, err := s.store.GetBotOTPByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "challenge not found")
		return
	}
	status := string(ch.Status)
	if ch.Status == domain.BotOTPPending && time.Now().UTC().After(ch.ExpiresAt) {
		status = "expired"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     status,
		"expires_at": ch.ExpiresAt,
	})
}

func (s *Server) handleBotOTPExchange(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("bototpex:"+clientIP(r), 15) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var req struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.ChallengeID) == "" || strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "challenge_id and code are required")
		return
	}
	ch, err := s.store.GetBotOTPByID(r.Context(), strings.TrimSpace(req.ChallengeID))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid challenge")
		return
	}
	now := time.Now().UTC()
	if now.After(ch.ExpiresAt) {
		writeError(w, http.StatusGone, "challenge expired")
		return
	}
	if !auth.EqualConstantTime(ch.CodeHash, auth.HashToken(strings.TrimSpace(req.Code))) {
		writeError(w, http.StatusUnauthorized, "invalid code")
		return
	}
	if ch.Status == domain.BotOTPPending {
		writeError(w, http.StatusConflict, "waiting for telegram confirmation")
		return
	}
	if ch.Status != domain.BotOTPApproved {
		writeError(w, http.StatusUnauthorized, "challenge cannot be exchanged")
		return
	}
	if err = s.store.UpdateBotOTPStatus(r.Context(), ch.ID, domain.BotOTPConsumed); err != nil {
		writeDomainError(w, err)
		return
	}
	admin, err := s.store.GetAdminByID(r.Context(), ch.AdminID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "admin account unavailable")
		return
	}
	admin.LastLoginAt = &now
	_ = s.store.UpdateAdmin(r.Context(), admin)

	csrf, err := s.issueSessionCookie(w, r, admin.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: admin.ID, Contour: contourWeb, Action: "bot_otp_login", TargetID: ch.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{"admin": admin, "csrf_token": csrf})
}

func (s *Server) handlePatchAuthMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TelegramID *int64 `json:"telegram_id"`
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
	if req.TelegramID != nil && *req.TelegramID <= 0 {
		admin.TelegramID = nil
	} else {
		admin.TelegramID = req.TelegramID
	}
	if err = s.store.UpdateAdmin(r.Context(), admin); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: admin.ID, Contour: contourWeb, Action: "update_admin_profile",
	})
	writeJSON(w, http.StatusOK, map[string]any{"admin": admin})
}

func generateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate otp code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func truncateUA(ua string) string {
	s := strings.TrimSpace(ua)
	if len(s) > 200 {
		return s[:200]
	}
	return s
}
