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

const inviteColumns = `id, code, label, node_id, interface_name, device_type, tunnel_mode,
	peer_expiry_days, max_uses, used_count, max_configs_per_user, expires_at, revoked_at, created_by, created_at`

// CreateInvite inserts a new shareable onboarding invite.
func (d *DB) CreateInvite(ctx context.Context, inv *domain.Invite) error {
	if inv.ID == "" {
		inv.ID = uuid.NewString()
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	if inv.DeviceType == "" {
		inv.DeviceType = domain.DeviceStandard
	}
	if inv.TunnelMode == "" {
		inv.TunnelMode = "full"
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO invites (`+inviteColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, inv.Code, inv.Label, inv.NodeID, inv.InterfaceName, string(inv.DeviceType), inv.TunnelMode,
		inv.PeerExpiryDays, inv.MaxUses, inv.UsedCount, nullInt(inv.MaxConfigsPerUser),
		formatTimePtr(inv.ExpiresAt), formatTimePtr(inv.RevokedAt), inv.CreatedBy, formatTime(inv.CreatedAt),
	)
	return mapSQLiteErr(err)
}

// GetInviteByID retrieves an invite by UUID.
func (d *DB) GetInviteByID(ctx context.Context, id string) (*domain.Invite, error) {
	return d.getInviteWhere(ctx, "id = ?", id)
}

// GetInviteByCode retrieves an invite by its short URL-safe code.
func (d *DB) GetInviteByCode(ctx context.Context, code string) (*domain.Invite, error) {
	return d.getInviteWhere(ctx, "code = ?", code)
}

func (d *DB) getInviteWhere(ctx context.Context, clause string, arg any) (*domain.Invite, error) {
	row := d.reader.QueryRowContext(ctx, "SELECT "+inviteColumns+" FROM invites WHERE "+clause, arg)
	return scanInvite(row)
}

// ListInvites returns recent invites ordered newest first.
func (d *DB) ListInvites(ctx context.Context, limit int) ([]domain.Invite, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := d.reader.QueryContext(ctx,
		"SELECT "+inviteColumns+" FROM invites ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Invite, 0, limit)
	for rows.Next() {
		inv, scanErr := scanInvite(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

// RevokeInvite marks an invite as revoked at the given timestamp.
func (d *DB) RevokeInvite(ctx context.Context, id string, at time.Time) error {
	res, err := d.writer.ExecContext(ctx,
		"UPDATE invites SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?",
		formatTime(at), id,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// DeleteInvite permanently deletes an invite and its redemption history.
func (d *DB) DeleteInvite(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM invites WHERE id = ?", id)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// FindRedemptionByInviteUser looks up an existing redemption by (invite_id, user_id).
func (d *DB) FindRedemptionByInviteUser(ctx context.Context, inviteID, userID string) (*domain.InviteRedemption, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT r.id, r.invite_id, r.user_id, COALESCE(r.peer_id, ''), r.redeemed_at,
		       COALESCE(NULLIF(u.username, ''), NULLIF(u.first_name, ''), r.user_id),
		       COALESCE(p.name, '')
		FROM invite_redemptions r
		LEFT JOIN users u ON u.id = r.user_id
		LEFT JOIN peers p ON p.id = r.peer_id
		WHERE r.invite_id = ? AND r.user_id = ?`, inviteID, userID)
	return scanInviteRedemption(row)
}

// TryClaimInviteSlot atomically increments used_count if the invite is active and under max_uses.
func (d *DB) TryClaimInviteSlot(ctx context.Context, inviteID string, now time.Time) error {
	nowStr := formatTime(now)
	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `
			UPDATE invites
			SET used_count = used_count + 1
			WHERE id = ?
			  AND revoked_at IS NULL
			  AND (expires_at IS NULL OR expires_at > ?)
			  AND (max_uses = 0 OR used_count < max_uses)`,
			inviteID, nowStr,
		)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrInviteExhausted
		}
		return nil
	})
}

// ReleaseInviteSlot decrements used_count (floored at 0) if peer provisioning fails after claiming.
func (d *DB) ReleaseInviteSlot(ctx context.Context, inviteID string) error {
	_, err := d.writer.ExecContext(ctx,
		"UPDATE invites SET used_count = CASE WHEN used_count > 0 THEN used_count - 1 ELSE 0 END WHERE id = ?",
		inviteID,
	)
	return mapSQLiteErr(err)
}

// RecordInviteRedemption inserts a redemption audit record for an invite.
func (d *DB) RecordInviteRedemption(ctx context.Context, r *domain.InviteRedemption) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.RedeemedAt.IsZero() {
		r.RedeemedAt = time.Now().UTC()
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO invite_redemptions (id, invite_id, user_id, peer_id, redeemed_at)
		VALUES (?, ?, ?, ?, ?)`,
		r.ID, r.InviteID, r.UserID, r.PeerID, formatTime(r.RedeemedAt),
	)
	return mapSQLiteErr(err)
}

// ListInviteRedemptions returns recent redemptions for an invite, newest first.
func (d *DB) ListInviteRedemptions(ctx context.Context, inviteID string, limit int) ([]domain.InviteRedemption, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.reader.QueryContext(ctx, `
		SELECT r.id, r.invite_id, r.user_id, COALESCE(r.peer_id, ''), r.redeemed_at,
		       COALESCE(NULLIF(u.username, ''), NULLIF(u.first_name, ''), r.user_id),
		       COALESCE(p.name, '')
		FROM invite_redemptions r
		LEFT JOIN users u ON u.id = r.user_id
		LEFT JOIN peers p ON p.id = r.peer_id
		WHERE r.invite_id = ?
		ORDER BY r.redeemed_at DESC LIMIT ?`, inviteID, limit)
	if err != nil {
		return nil, fmt.Errorf("list invite redemptions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.InviteRedemption, 0, limit)
	for rows.Next() {
		rec, scanErr := scanInviteRedemption(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

func scanInvite(s scanner) (*domain.Invite, error) {
	var (
		inv            domain.Invite
		devType        string
		maxCfg         sql.NullInt64
		expStr, revStr sql.NullString
		createdStr     string
	)
	err := s.Scan(
		&inv.ID, &inv.Code, &inv.Label, &inv.NodeID, &inv.InterfaceName, &devType, &inv.TunnelMode,
		&inv.PeerExpiryDays, &inv.MaxUses, &inv.UsedCount, &maxCfg, &expStr, &revStr, &inv.CreatedBy, &createdStr,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	inv.DeviceType = domain.DeviceType(devType)
	if maxCfg.Valid {
		v := int(maxCfg.Int64)
		inv.MaxConfigsPerUser = &v
	}
	inv.ExpiresAt = parseTimePtr(expStr)
	inv.RevokedAt = parseTimePtr(revStr)
	inv.CreatedAt = parseTime(createdStr)
	return &inv, nil
}

func scanInviteRedemption(s scanner) (*domain.InviteRedemption, error) {
	var (
		r      domain.InviteRedemption
		atStr  string
		uLabel string
	)
	if err := s.Scan(&r.ID, &r.InviteID, &r.UserID, &r.PeerID, &atStr, &uLabel, &r.PeerName); err != nil {
		return nil, mapSQLiteErr(err)
	}
	r.UserLabel = strings.TrimSpace(uLabel)
	r.RedeemedAt = parseTime(atStr)
	return &r, nil
}
