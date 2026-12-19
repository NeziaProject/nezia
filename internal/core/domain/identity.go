// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// User represents a channel-independent VPN identity (UUID primary key, ADR-0011).
// TelegramID is an optional binding rather than the primary key (completes N1.3).
type User struct {
	ID            string    `json:"id"`
	TelegramID    *int64    `json:"telegram_id,omitempty"`
	Username      string    `json:"username"`
	FirstName     string    `json:"first_name"`
	Language      string    `json:"language"`
	IsAdmin       bool      `json:"is_admin"`
	APIKeyHash    string    `json:"-"`
	MaxConfigs    *int      `json:"max_configs,omitempty"`
	RejectedCount int       `json:"rejected_count"`
	PeerCount     int       `json:"peer_count"`
	MonthRx       int64     `json:"month_rx"`
	MonthTx       int64     `json:"month_tx"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// AdminAccount holds Web Admin Panel credentials (Argon2id + AES-256-GCM TOTP).
type AdminAccount struct {
	ID            string     `json:"id"`
	Username      string     `json:"username"`
	PasswordHash  string     `json:"-"`
	TOTPSecretEnc string     `json:"-"`
	TOTPEnabled   bool       `json:"totp_enabled"`
	TelegramID    *int64     `json:"telegram_id,omitempty"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// WebSession tracks an active browser session (HttpOnly cookie + CSRF token).
type WebSession struct {
	ID        string    `json:"id"`
	AdminID   string    `json:"admin_id"`
	TokenHash string    `json:"-"`
	CSRFToken string    `json:"-"`
	IPAddress string    `json:"ip_address"`
	UserAgent string    `json:"user_agent"`
	ExpiresAt time.Time `json:"expires_at"`
	LastSeen  time.Time `json:"last_seen"`
	CreatedAt time.Time `json:"created_at"`
}

// SetupToken is a single-use, time-limited token for Day-1 /setup onboarding.
type SetupToken struct {
	TokenHash  string     `json:"-"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// BotOTPStatus defines the lifecycle of a Telegram Bot Web login challenge.
type BotOTPStatus string

// Supported Bot OTP challenge lifecycle states.
const (
	BotOTPPending  BotOTPStatus = "pending"
	BotOTPApproved BotOTPStatus = "approved"
	BotOTPRejected BotOTPStatus = "rejected"
	BotOTPConsumed BotOTPStatus = "consumed"
)

// BotOTPChallenge binds a web login request to explicit Telegram button confirmation.
type BotOTPChallenge struct {
	ID         string       `json:"id"`
	CodeHash   string       `json:"-"`
	AdminID    string       `json:"admin_id"`
	TelegramID int64        `json:"telegram_id"`
	Status     BotOTPStatus `json:"status"`
	IPAddress  string       `json:"ip_address"`
	UserAgent  string       `json:"user_agent"`
	ExpiresAt  time.Time    `json:"expires_at"`
	CreatedAt  time.Time    `json:"created_at"`
}
