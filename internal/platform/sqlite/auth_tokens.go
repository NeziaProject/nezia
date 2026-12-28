// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CreateSetupToken inserts a new single-use Day-1 /setup token.
func (d *DB) CreateSetupToken(ctx context.Context, t *domain.SetupToken) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	_, err := d.writer.ExecContext(ctx,
		"INSERT INTO setup_tokens (token_hash, expires_at, created_at) VALUES (?, ?, ?)",
		t.TokenHash, formatTime(t.ExpiresAt), formatTime(t.CreatedAt),
	)
	return mapSQLiteErr(err)
}

// ConsumeSetupToken atomically consumes a valid, unexpired setup token inside BEGIN IMMEDIATE.
func (d *DB) ConsumeSetupToken(ctx context.Context, tokenHash string, now time.Time) error {
	nowStr := formatTime(now)
	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `
			UPDATE setup_tokens SET consumed_at = ?
			WHERE token_hash = ? AND consumed_at IS NULL AND expires_at >= ?`,
			nowStr, tokenHash, nowStr,
		)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrTokenExpired
		}
		return nil
	})
}

// RecordTOTPReplay atomically records (scopeHash, code) and rejects replays (BEGIN IMMEDIATE).
func (d *DB) RecordTOTPReplay(ctx context.Context, scopeHash, code string, expiresAt time.Time) error {
	nowStr := formatTime(time.Now().UTC())
	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		_, _ = conn.ExecContext(ctx, "DELETE FROM totp_replays WHERE expires_at < ?", nowStr)
		_, err := conn.ExecContext(ctx,
			"INSERT INTO totp_replays (scope_hash, code, expires_at) VALUES (?, ?, ?)",
			scopeHash, code, formatTime(expiresAt),
		)
		if err != nil {
			if errors.Is(mapSQLiteErr(err), domain.ErrConflict) {
				return domain.ErrReplayDetected
			}
			return err
		}
		return nil
	})
}

// CreateBotOTP inserts a Telegram Bot Web OTP challenge after pruning expired/consumed rows (H-21).
func (d *DB) CreateBotOTP(ctx context.Context, c *domain.BotOTPChallenge) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Status == "" {
		c.Status = domain.BotOTPPending
	}
	nowStr := formatTime(time.Now().UTC())
	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		_, _ = conn.ExecContext(ctx,
			"DELETE FROM bot_otp_challenges WHERE expires_at < ? OR status IN ('consumed', 'rejected')", nowStr)
		_, err := conn.ExecContext(ctx, `
			INSERT INTO bot_otp_challenges (id, code_hash, admin_id, telegram_id, status, ip_address, user_agent, expires_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, c.CodeHash, c.AdminID, c.TelegramID, string(c.Status),
			c.IPAddress, c.UserAgent, formatTime(c.ExpiresAt), formatTime(c.CreatedAt),
		)
		return mapSQLiteErr(err)
	})
}

// GetBotOTPByID fetches a Bot OTP challenge by UUID.
func (d *DB) GetBotOTPByID(ctx context.Context, id string) (*domain.BotOTPChallenge, error) {
	return d.getBotOTPWhere(ctx, "id = ?", id)
}

// GetBotOTPByCodeHash fetches a Bot OTP challenge by SHA-256 code hash.
func (d *DB) GetBotOTPByCodeHash(ctx context.Context, hash string) (*domain.BotOTPChallenge, error) {
	return d.getBotOTPWhere(ctx, "code_hash = ?", hash)
}

func (d *DB) getBotOTPWhere(ctx context.Context, clause string, arg any) (*domain.BotOTPChallenge, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, code_hash, admin_id, telegram_id, status, ip_address, user_agent, expires_at, created_at
		FROM bot_otp_challenges WHERE `+clause, arg)
	var (
		c               domain.BotOTPChallenge
		status, exp, cr string
	)
	if err := row.Scan(&c.ID, &c.CodeHash, &c.AdminID, &c.TelegramID, &status, &c.IPAddress, &c.UserAgent, &exp, &cr); err != nil {
		return nil, mapSQLiteErr(err)
	}
	c.Status = domain.BotOTPStatus(status)
	c.ExpiresAt = parseTime(exp)
	c.CreatedAt = parseTime(cr)
	return &c, nil
}

// UpdateBotOTPStatus transitions a Bot OTP challenge status atomically.
// Transitioning to consumed requires status = 'approved' and unexpired challenge (H-21).
func (d *DB) UpdateBotOTPStatus(ctx context.Context, id string, status domain.BotOTPStatus) error {
	if status == domain.BotOTPConsumed {
		nowStr := formatTime(time.Now().UTC())
		res, err := d.writer.ExecContext(ctx,
			"UPDATE bot_otp_challenges SET status = ? WHERE id = ? AND status = ? AND expires_at >= ?",
			string(status), id, string(domain.BotOTPApproved), nowStr,
		)
		if err != nil {
			return err
		}
		if n, rErr := res.RowsAffected(); rErr != nil {
			return rErr
		} else if n == 0 {
			return domain.ErrTokenExpired
		}
		return nil
	}
	res, err := d.writer.ExecContext(ctx, "UPDATE bot_otp_challenges SET status = ? WHERE id = ?", string(status), id)
	if err != nil {
		return err
	}
	return checkRowsAffected(res)
}
