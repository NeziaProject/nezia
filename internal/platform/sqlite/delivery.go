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

// CreateDeliveryToken stores a revocable /sub/<token> link hash.
func (d *DB) CreateDeliveryToken(ctx context.Context, t *domain.DeliveryToken) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO delivery_tokens (id, peer_id, token_hash, created_by, expires_at, revoked_at, access_count, last_accessed_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.PeerID, t.TokenHash, t.CreatedBy, formatTimePtr(t.ExpiresAt),
		formatTimePtr(t.RevokedAt), t.AccessCount, formatTimePtr(t.LastAccessedAt), formatTime(t.CreatedAt),
	)
	return mapSQLiteErr(err)
}

// GetDeliveryTokenByHash fetches a delivery token by its SHA-256 hash.
func (d *DB) GetDeliveryTokenByHash(ctx context.Context, hash string) (*domain.DeliveryToken, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, peer_id, token_hash, created_by, expires_at, revoked_at, access_count, last_accessed_at, created_at
		FROM delivery_tokens WHERE token_hash = ?`, hash)
	return scanDeliveryToken(row)
}

// GetActiveDeliveryTokenByPeer returns the latest non-revoked token for peerID.
func (d *DB) GetActiveDeliveryTokenByPeer(ctx context.Context, peerID string) (*domain.DeliveryToken, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, peer_id, token_hash, created_by, expires_at, revoked_at, access_count, last_accessed_at, created_at
		FROM delivery_tokens WHERE peer_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, peerID)
	return scanDeliveryToken(row)
}

// TouchDeliveryToken increments access_count and records last_accessed_at.
func (d *DB) TouchDeliveryToken(ctx context.Context, id string, at time.Time) error {
	_, err := d.writer.ExecContext(ctx,
		"UPDATE delivery_tokens SET access_count = access_count + 1, last_accessed_at = ? WHERE id = ?",
		formatTime(at), id,
	)
	return err
}

// RevokeDeliveryTokensByPeer marks all active tokens for peerID as revoked.
func (d *DB) RevokeDeliveryTokensByPeer(ctx context.Context, peerID string, at time.Time) (int64, error) {
	res, err := d.writer.ExecContext(ctx,
		"UPDATE delivery_tokens SET revoked_at = ? WHERE peer_id = ? AND revoked_at IS NULL",
		formatTime(at), peerID,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanDeliveryToken(s scanner) (*domain.DeliveryToken, error) {
	var (
		t                 domain.DeliveryToken
		exp, rev, lastAcc sql.NullString
		created           string
	)
	if err := s.Scan(&t.ID, &t.PeerID, &t.TokenHash, &t.CreatedBy, &exp, &rev, &t.AccessCount, &lastAcc, &created); err != nil {
		return nil, mapSQLiteErr(err)
	}
	t.ExpiresAt = parseTimePtr(exp)
	t.RevokedAt = parseTimePtr(rev)
	t.LastAccessedAt = parseTimePtr(lastAcc)
	t.CreatedAt = parseTime(created)
	return &t, nil
}
