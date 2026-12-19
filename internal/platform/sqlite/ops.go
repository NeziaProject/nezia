// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// InsertTrafficSnapshot records an aggregate traffic point for 7d/30d charts.
func (d *DB) InsertTrafficSnapshot(ctx context.Context, s *domain.TrafficSnapshot) error {
	if s.CapturedAt.IsZero() {
		s.CapturedAt = time.Now().UTC()
	}
	res, err := d.writer.ExecContext(ctx, `
		INSERT INTO traffic_snapshots (node_id, total_rx, total_tx, active_peers, captured_at)
		VALUES (?, ?, ?, ?, ?)`,
		s.NodeID, s.TotalRx, s.TotalTx, s.ActivePeers, formatTime(s.CapturedAt),
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	if id, idErr := res.LastInsertId(); idErr == nil {
		s.ID = id
	}
	return nil
}

// ListTrafficSnapshots returns snapshots captured at or after since (optionally scoped to nodeID).
func (d *DB) ListTrafficSnapshots(ctx context.Context, nodeID string, since time.Time) ([]domain.TrafficSnapshot, error) {
	query := "SELECT id, node_id, total_rx, total_tx, active_peers, captured_at FROM traffic_snapshots WHERE captured_at >= ?"
	args := []any{formatTime(since)}
	if nodeID != "" {
		query += " AND node_id = ?"
		args = append(args, nodeID)
	}
	query += " ORDER BY captured_at ASC"
	rows, err := d.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.TrafficSnapshot, 0)
	for rows.Next() {
		var (
			s        domain.TrafficSnapshot
			captured string
		)
		if err := rows.Scan(&s.ID, &s.NodeID, &s.TotalRx, &s.TotalTx, &s.ActivePeers, &captured); err != nil {
			return nil, err
		}
		s.CapturedAt = parseTime(captured)
		out = append(out, s)
	}
	return out, rows.Err()
}

// InsertFleetEvent records an edge-triggered fleet/node/link event.
func (d *DB) InsertFleetEvent(ctx context.Context, e *domain.FleetEvent) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Severity == "" {
		e.Severity = "info"
	}
	res, err := d.writer.ExecContext(ctx, `
		INSERT INTO fleet_events (node_id, severity, kind, message, details, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		e.NodeID, e.Severity, e.Kind, e.Message, rawJSONNull(e.Details), formatTime(e.CreatedAt),
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	if id, idErr := res.LastInsertId(); idErr == nil {
		e.ID = id
	}
	return nil
}

// ListFleetEvents lists recent fleet events (optionally filtered by nodeID).
func (d *DB) ListFleetEvents(ctx context.Context, nodeID string, limit int) ([]domain.FleetEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := "SELECT id, node_id, severity, kind, message, details, created_at FROM fleet_events"
	var args []any
	if nodeID != "" {
		query += " WHERE node_id = ?"
		args = append(args, nodeID)
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := d.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.FleetEvent, 0, limit)
	for rows.Next() {
		var (
			e   domain.FleetEvent
			det sql.NullString
			cr  string
		)
		if err := rows.Scan(&e.ID, &e.NodeID, &e.Severity, &e.Kind, &e.Message, &det, &cr); err != nil {
			return nil, err
		}
		e.Details = nullToRawJSON(det)
		e.CreatedAt = parseTime(cr)
		out = append(out, e)
	}
	return out, rows.Err()
}

// InsertAuditLog records a privileged action.
func (d *DB) InsertAuditLog(ctx context.Context, a *domain.AuditLog) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	if a.Contour == "" {
		a.Contour = "web"
	}
	res, err := d.writer.ExecContext(ctx, `
		INSERT INTO audit_logs (actor_id, contour, action, target_id, details, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		a.ActorID, a.Contour, a.Action, a.TargetID, rawJSONNull(a.Details), formatTime(a.CreatedAt),
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	if id, idErr := res.LastInsertId(); idErr == nil {
		a.ID = id
	}
	return nil
}

// ListAuditLogs returns paginated audit log entries optionally filtered by action.
func (d *DB) ListAuditLogs(ctx context.Context, action string, limit, offset int) ([]domain.AuditLog, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where := ""
	var args []any
	if action != "" {
		where = " WHERE action = ?"
		args = append(args, action)
	}
	var total int
	if err := d.reader.QueryRowContext(ctx, "SELECT COUNT(1) FROM audit_logs"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	qArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := d.reader.QueryContext(ctx, `
		SELECT id, actor_id, contour, action, target_id, details, created_at
		FROM audit_logs`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditLog, 0, limit)
	for rows.Next() {
		var (
			a   domain.AuditLog
			det sql.NullString
			cr  string
		)
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Contour, &a.Action, &a.TargetID, &det, &cr); err != nil {
			return nil, 0, err
		}
		a.Details = nullToRawJSON(det)
		a.CreatedAt = parseTime(cr)
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// GetSetting fetches a system setting by key.
func (d *DB) GetSetting(ctx context.Context, key string) (*domain.SystemSetting, error) {
	row := d.reader.QueryRowContext(ctx,
		"SELECT key, value, encrypted, updated_at FROM system_settings WHERE key = ?", key)
	var (
		s   domain.SystemSetting
		enc int
		upd string
	)
	if err := row.Scan(&s.Key, &s.Value, &enc, &upd); err != nil {
		return nil, mapSQLiteErr(err)
	}
	s.Encrypted = enc != 0
	s.UpdatedAt = parseTime(upd)
	return &s, nil
}

// ListSettings returns all system settings ordered by key.
func (d *DB) ListSettings(ctx context.Context) ([]domain.SystemSetting, error) {
	rows, err := d.reader.QueryContext(ctx,
		"SELECT key, value, encrypted, updated_at FROM system_settings ORDER BY key ASC")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.SystemSetting, 0)
	for rows.Next() {
		var (
			s   domain.SystemSetting
			enc int
			upd string
		)
		if err := rows.Scan(&s.Key, &s.Value, &enc, &upd); err != nil {
			return nil, err
		}
		s.Encrypted = enc != 0
		s.UpdatedAt = parseTime(upd)
		out = append(out, s)
	}
	return out, rows.Err()
}

// UpsertSetting inserts or updates a system setting.
func (d *DB) UpsertSetting(ctx context.Context, s *domain.SystemSetting) error {
	s.UpdatedAt = time.Now().UTC()
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO system_settings (key, value, encrypted, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			encrypted = excluded.encrypted,
			updated_at = excluded.updated_at`,
		s.Key, s.Value, boolToInt(s.Encrypted), formatTime(s.UpdatedAt),
	)
	return mapSQLiteErr(err)
}
