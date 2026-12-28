// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package tgbot implements Nezia 2.0's built-in optional Telegram Bot
// (github.com/go-telegram/bot) with live Settings reload, token redaction,
// RU/EN i18n, Web OTP /weblogin, and real-time fleet alerts (ADR-0011).
package tgbot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// System settings keys read by the built-in Telegram bot.
const (
	SettingEnabled       = "telegram_bot_enabled"
	SettingToken         = "telegram_bot_token"
	SettingAdminIDs      = "telegram_bot_admin_ids"
	SettingAlertsEnabled = "telegram_bot_alerts_enabled"
	SettingPublicBaseURL = "public_base_url"
)

var telegramTokenPattern = regexp.MustCompile(`bot\d+:[A-Za-z0-9_-]{10,}`)

// Status describes the live runtime state of the built-in Telegram bot.
type Status struct {
	Enabled     bool
	Running     bool
	BotUsername string
	LastError   string
	StartedAt   *time.Time
}

// Option customizes Manager construction (primarily for local mock Bot API tests).
type Option func(*Manager)

// WithServerURL overrides the Telegram Bot API endpoint URL.
func WithServerURL(u string) Option {
	return func(m *Manager) { m.serverURL = u }
}

// WithHTTPClient injects a custom HTTP client for Bot API calls.
func WithHTTPClient(c *http.Client) Option {
	return func(m *Manager) { m.httpClient = c }
}

// WithPollTimeout sets the long-polling timeout passed to go-telegram/bot.
func WithPollTimeout(d time.Duration) Option {
	return func(m *Manager) { m.pollTimeout = d }
}

// RuntimeConfig holds the active Telegram bot configuration loaded from SQLite.
type RuntimeConfig struct {
	Enabled             bool
	Token               string
	AdminIDs            map[int64]bool
	AlertsEnabled       bool
	PublicBaseURL       string
	BackupSchedule      string
	BackupPassphrase    string
	BackupPassphraseErr error
	Fingerprint         string
}

// LoadConfig reads Telegram bot settings from store and decrypts the bot token via sealer.
func LoadConfig(ctx context.Context, st store.Store, sealer *auth.Sealer) (RuntimeConfig, error) {
	cfg := RuntimeConfig{
		AdminIDs:      make(map[int64]bool),
		AlertsEnabled: true,
	}

	if val, err := getSettingValue(ctx, st, SettingEnabled); err != nil {
		return cfg, err
	} else {
		cfg.Enabled = parseBool(val, false)
	}

	if tokSetting, err := st.GetSetting(ctx, SettingToken); err == nil {
		raw := strings.TrimSpace(tokSetting.Value)
		if raw != "" {
			if tokSetting.Encrypted && sealer != nil {
				plain, openErr := sealer.Open(raw)
				if openErr != nil {
					return cfg, openErr
				}
				cfg.Token = strings.TrimSpace(plain)
			} else {
				cfg.Token = raw
			}
		}
	} else if !errors.Is(err, domain.ErrNotFound) {
		return cfg, err
	}

	if val, err := getSettingValue(ctx, st, SettingAdminIDs); err != nil {
		return cfg, err
	} else {
		cfg.AdminIDs = parseAdminIDs(val)
	}

	if val, err := getSettingValue(ctx, st, SettingAlertsEnabled); err != nil {
		return cfg, err
	} else if val != "" {
		cfg.AlertsEnabled = parseBool(val, true)
	}

	if val, err := getSettingValue(ctx, st, SettingPublicBaseURL); err != nil {
		return cfg, err
	} else {
		cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(val), "/")
	}

	if val, err := getSettingValue(ctx, st, SettingBackupSchedule); err != nil {
		return cfg, err
	} else {
		cfg.BackupSchedule = strings.ToLower(strings.TrimSpace(val))
	}

	if bpSetting, err := st.GetSetting(ctx, SettingBackupPassphrase); err == nil {
		raw := strings.TrimSpace(bpSetting.Value)
		if raw != "" {
			if bpSetting.Encrypted && sealer != nil {
				plain, openErr := sealer.Open(raw)
				if openErr != nil {
					// Fail-closed: never send a plaintext backup when sealed passphrase fails to decrypt (H-30).
					cfg.BackupPassphraseErr = openErr
				} else {
					cfg.BackupPassphrase = strings.TrimSpace(plain)
				}
			} else {
				cfg.BackupPassphrase = raw
			}
		}
	}

	cfg.Fingerprint = computeFingerprint(&cfg)
	return cfg, nil
}

// RedactToken strips both the known bot token and any Telegram Bot API token URL segment.
func RedactToken(msg, token string) string {
	out := msg
	if tok := strings.TrimSpace(token); tok != "" {
		out = strings.ReplaceAll(out, tok, "[REDACTED]")
	}
	return telegramTokenPattern.ReplaceAllString(out, "bot[REDACTED]")
}

func getSettingValue(ctx context.Context, st store.Store, key string) (string, error) {
	s, err := st.GetSetting(ctx, key)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(s.Value), nil
}

func parseBool(v string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func parseAdminIDs(raw string) map[int64]bool {
	out := make(map[int64]bool)
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	for _, f := range fields {
		id, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64)
		if err == nil && id > 0 {
			out[id] = true
		}
	}
	return out
}

func computeFingerprint(cfg *RuntimeConfig) string {
	ids := make([]int64, 0, len(cfg.AdminIDs))
	for id := range cfg.AdminIDs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var b strings.Builder
	b.WriteString(strconv.FormatBool(cfg.Enabled))
	b.WriteByte('|')
	b.WriteString(cfg.Token)
	b.WriteByte('|')
	b.WriteString(strconv.FormatBool(cfg.AlertsEnabled))
	b.WriteByte('|')
	b.WriteString(cfg.PublicBaseURL)
	b.WriteByte('|')
	b.WriteString(cfg.BackupSchedule)
	b.WriteByte('|')
	b.WriteString(cfg.BackupPassphrase)
	for _, id := range ids {
		b.WriteByte(',')
		b.WriteString(strconv.FormatInt(id, 10))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
