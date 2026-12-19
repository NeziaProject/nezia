// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CountAdmins returns the number of configured Web Admin Panel accounts.
func (d *DB) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := d.reader.QueryRowContext(ctx, "SELECT COUNT(1) FROM admin_accounts").Scan(&n)
	return n, err
}

// CreateAdmin inserts a new Web Admin account.
func (d *DB) CreateAdmin(ctx context.Context, a *domain.AdminAccount) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO admin_accounts (id, username, password_hash, totp_secret_enc, totp_enabled, telegram_id, last_login_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Username, a.PasswordHash, a.TOTPSecretEnc, boolToInt(a.TOTPEnabled),
		nullInt64(a.TelegramID), formatTimePtr(a.LastLoginAt), formatTime(a.CreatedAt), formatTime(a.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetAdminByID fetches an admin account by UUID.
func (d *DB) GetAdminByID(ctx context.Context, id string) (*domain.AdminAccount, error) {
	return d.getAdminWhere(ctx, "id = ?", id)
}

// GetAdminByUsername fetches an admin account by login username.
func (d *DB) GetAdminByUsername(ctx context.Context, username string) (*domain.AdminAccount, error) {
	return d.getAdminWhere(ctx, "username = ?", username)
}

// GetAdminByTelegramID fetches an admin account bound to tgID.
func (d *DB) GetAdminByTelegramID(ctx context.Context, tgID int64) (*domain.AdminAccount, error) {
	return d.getAdminWhere(ctx, "telegram_id = ?", tgID)
}

func (d *DB) getAdminWhere(ctx context.Context, clause string, arg any) (*domain.AdminAccount, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, username, password_hash, totp_secret_enc, totp_enabled, telegram_id, last_login_at, created_at, updated_at
		FROM admin_accounts WHERE `+clause, arg)
	var (
		a                domain.AdminAccount
		totpOn           int
		tgID             sql.NullInt64
		lastLogin        sql.NullString
		created, updated string
	)
	if err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.TOTPSecretEnc, &totpOn, &tgID, &lastLogin, &created, &updated); err != nil {
		return nil, mapSQLiteErr(err)
	}
	a.TOTPEnabled = totpOn != 0
	if tgID.Valid {
		v := tgID.Int64
		a.TelegramID = &v
	}
	a.LastLoginAt = parseTimePtr(lastLogin)
	a.CreatedAt = parseTime(created)
	a.UpdatedAt = parseTime(updated)
	return &a, nil
}

// UpdateAdmin persists password, TOTP, Telegram binding, or last-login updates.
func (d *DB) UpdateAdmin(ctx context.Context, a *domain.AdminAccount) error {
	a.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE admin_accounts
		SET username = ?, password_hash = ?, totp_secret_enc = ?, totp_enabled = ?,
		    telegram_id = ?, last_login_at = ?, updated_at = ?
		WHERE id = ?`,
		a.Username, a.PasswordHash, a.TOTPSecretEnc, boolToInt(a.TOTPEnabled),
		nullInt64(a.TelegramID), formatTimePtr(a.LastLoginAt), formatTime(a.UpdatedAt), a.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// CreateSession stores a new browser session.
func (d *DB) CreateSession(ctx context.Context, s *domain.WebSession) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	if s.LastSeen.IsZero() {
		s.LastSeen = now
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO web_sessions (id, admin_id, token_hash, csrf_token, ip_address, user_agent, expires_at, last_seen, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.AdminID, s.TokenHash, s.CSRFToken, s.IPAddress, s.UserAgent,
		formatTime(s.ExpiresAt), formatTime(s.LastSeen), formatTime(s.CreatedAt),
	)
	return mapSQLiteErr(err)
}

// GetSessionByTokenHash fetches a session by SHA-256 hash of the session cookie.
func (d *DB) GetSessionByTokenHash(ctx context.Context, hash string) (*domain.WebSession, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, admin_id, token_hash, csrf_token, ip_address, user_agent, expires_at, last_seen, created_at
		FROM web_sessions WHERE token_hash = ?`, hash)
	return scanSession(row)
}

// ListSessionsByAdmin lists active sessions for an admin account.
func (d *DB) ListSessionsByAdmin(ctx context.Context, adminID string) ([]domain.WebSession, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT id, admin_id, token_hash, csrf_token, ip_address, user_agent, expires_at, last_seen, created_at
		FROM web_sessions WHERE admin_id = ? ORDER BY last_seen DESC`, adminID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.WebSession, 0)
	for rows.Next() {
		s, scanErr := scanSession(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// TouchSession updates the last_seen timestamp of a session.
func (d *DB) TouchSession(ctx context.Context, id string, seen time.Time) error {
	_, err := d.writer.ExecContext(ctx, "UPDATE web_sessions SET last_seen = ? WHERE id = ?", formatTime(seen), id)
	return err
}

// DeleteSession revokes a single browser session.
func (d *DB) DeleteSession(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM web_sessions WHERE id = ?", id)
	if err != nil {
		return err
	}
	return checkRowsAffected(res)
}

// DeleteSessionsByAdmin revokes all sessions for adminID.
func (d *DB) DeleteSessionsByAdmin(ctx context.Context, adminID string) error {
	_, err := d.writer.ExecContext(ctx, "DELETE FROM web_sessions WHERE admin_id = ?", adminID)
	return err
}

// PruneExpiredSessions removes expired sessions.
func (d *DB) PruneExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM web_sessions WHERE expires_at < ?", formatTime(now))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanSession(s scanner) (*domain.WebSession, error) {
	var (
		ws            domain.WebSession
		exp, seen, cr string
	)
	if err := s.Scan(&ws.ID, &ws.AdminID, &ws.TokenHash, &ws.CSRFToken, &ws.IPAddress, &ws.UserAgent, &exp, &seen, &cr); err != nil {
		return nil, mapSQLiteErr(err)
	}
	ws.ExpiresAt = parseTime(exp)
	ws.LastSeen = parseTime(seen)
	ws.CreatedAt = parseTime(cr)
	return &ws, nil
}
