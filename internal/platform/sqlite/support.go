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

// CreateRequest inserts a user VPN access request.
func (d *DB) CreateRequest(ctx context.Context, r *domain.VPNRequest) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if r.Protocol == "" {
		r.Protocol = domain.ProtocolAWG
	}
	if r.DeviceType == "" {
		r.DeviceType = domain.DeviceStandard
	}
	if r.Status == "" {
		r.Status = domain.RequestPending
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO vpn_requests (id, user_id, node_id, protocol, device_type, label, status, reason, peer_id, processed_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.UserID, r.NodeID, string(r.Protocol), string(r.DeviceType), r.Label,
		string(r.Status), r.Reason, nullStr(r.PeerID), nullStr(r.ProcessedBy),
		formatTime(r.CreatedAt), formatTime(r.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetRequestByID fetches a VPN request by UUID.
func (d *DB) GetRequestByID(ctx context.Context, id string) (*domain.VPNRequest, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, user_id, node_id, protocol, device_type, label, status, reason, peer_id, processed_by, created_at, updated_at
		FROM vpn_requests WHERE id = ?`, id)
	return scanRequest(row)
}

// ListRequests lists VPN requests optionally filtered by status.
func (d *DB) ListRequests(ctx context.Context, status domain.RequestStatus, limit, offset int) ([]domain.VPNRequest, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT id, user_id, node_id, protocol, device_type, label, status, reason, peer_id, processed_by, created_at, updated_at FROM vpn_requests`
	var args []any
	if status != "" {
		query += " WHERE status = ?"
		args = append(args, string(status))
	}
	query += " ORDER BY created_at DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := d.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.VPNRequest, 0, limit)
	for rows.Next() {
		r, scanErr := scanRequest(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// UpdateRequest persists request approval/rejection state.
func (d *DB) UpdateRequest(ctx context.Context, r *domain.VPNRequest) error {
	r.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE vpn_requests SET status = ?, reason = ?, peer_id = ?, processed_by = ?, updated_at = ?
		WHERE id = ?`,
		string(r.Status), r.Reason, nullStr(r.PeerID), nullStr(r.ProcessedBy), formatTime(r.UpdatedAt), r.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

func scanRequest(s scanner) (*domain.VPNRequest, error) {
	var (
		r                                        domain.VPNRequest
		proto, devType, status, created, updated string
		peerID, procBy                           sql.NullString
	)
	err := s.Scan(
		&r.ID, &r.UserID, &r.NodeID, &proto, &devType, &r.Label, &status,
		&r.Reason, &peerID, &procBy, &created, &updated,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	r.Protocol = domain.Protocol(proto)
	r.DeviceType = domain.DeviceType(devType)
	r.Status = domain.RequestStatus(status)
	if peerID.Valid {
		v := peerID.String
		r.PeerID = &v
	}
	if procBy.Valid {
		v := procBy.String
		r.ProcessedBy = &v
	}
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	return &r, nil
}
