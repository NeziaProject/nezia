// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CreateUser inserts a new channel-independent user record.
func (d *DB) CreateUser(ctx context.Context, u *domain.User) error {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	if u.Language == "" {
		u.Language = "en"
	}

	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO users (id, telegram_id, username, first_name, language, is_admin, api_key_hash, max_configs, rejected_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, nullInt64(u.TelegramID), u.Username, u.FirstName, u.Language,
		boolToInt(u.IsAdmin), u.APIKeyHash, nullInt(u.MaxConfigs), u.RejectedCount,
		formatTime(u.CreatedAt), formatTime(u.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetUserByID retrieves a user by UUID.
func (d *DB) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	return d.getUserWhere(ctx, "id = ?", id)
}

// GetUserByTelegramID retrieves a user by optional Telegram ID.
func (d *DB) GetUserByTelegramID(ctx context.Context, tgID int64) (*domain.User, error) {
	return d.getUserWhere(ctx, "telegram_id = ?", tgID)
}

// GetUserByAPIKeyHash retrieves a user by SHA-256 hash of their personal API key.
func (d *DB) GetUserByAPIKeyHash(ctx context.Context, keyHash string) (*domain.User, error) {
	if strings.TrimSpace(keyHash) == "" {
		return nil, domain.ErrNotFound
	}
	return d.getUserWhere(ctx, "api_key_hash = ?", keyHash)
}

func (d *DB) getUserWhere(ctx context.Context, clause string, arg any) (*domain.User, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, telegram_id, username, first_name, language, is_admin, api_key_hash, max_configs, rejected_count, created_at, updated_at
		FROM users WHERE `+clause, arg)
	return scanUser(row)
}

// ListUsers returns paginated users filtered by optional search query.
func (d *DB) ListUsers(ctx context.Context, query string, limit, offset int) ([]domain.User, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		where string
		args  []any
	)
	if q := strings.TrimSpace(query); q != "" {
		like := "%" + q + "%"
		where = " WHERE username LIKE ? OR first_name LIKE ? OR id LIKE ? OR CAST(telegram_id AS TEXT) LIKE ?"
		args = append(args, like, like, like, like)
	}

	var total int
	if err := d.reader.QueryRowContext(ctx, "SELECT COUNT(1) FROM users"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	qArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := d.reader.QueryContext(ctx, `
		SELECT id, telegram_id, username, first_name, language, is_admin, api_key_hash, max_configs, rejected_count, created_at, updated_at
		FROM users`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.User, 0, limit)
	for rows.Next() {
		u, scanErr := scanUser(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *u)
	}
	return out, total, rows.Err()
}

// UpdateUser persists mutations to an existing user record.
func (d *DB) UpdateUser(ctx context.Context, u *domain.User) error {
	u.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE users
		SET telegram_id = ?, username = ?, first_name = ?, language = ?, is_admin = ?,
		    api_key_hash = ?, max_configs = ?, rejected_count = ?, updated_at = ?
		WHERE id = ?`,
		nullInt64(u.TelegramID), u.Username, u.FirstName, u.Language, boolToInt(u.IsAdmin),
		u.APIKeyHash, nullInt(u.MaxConfigs), u.RejectedCount, formatTime(u.UpdatedAt), u.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// DeleteUser removes a user and cascades owned peers/requests/tickets.
func (d *DB) DeleteUser(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanUser(s scanner) (*domain.User, error) {
	var (
		u            domain.User
		tgID         sql.NullInt64
		maxCfg       sql.NullInt64
		isAdmin      int
		created, upd string
	)
	err := s.Scan(
		&u.ID, &tgID, &u.Username, &u.FirstName, &u.Language, &isAdmin,
		&u.APIKeyHash, &maxCfg, &u.RejectedCount, &created, &upd,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	if tgID.Valid {
		v := tgID.Int64
		u.TelegramID = &v
	}
	if maxCfg.Valid {
		v := int(maxCfg.Int64)
		u.MaxConfigs = &v
	}
	u.IsAdmin = isAdmin != 0
	u.CreatedAt = parseTime(created)
	u.UpdatedAt = parseTime(upd)
	return &u, nil
}

func nullInt64(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func nullStr(p *string) sql.NullString {
	if p == nil || *p == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

func checkRowsAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
