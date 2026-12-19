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

// CreateRelay inserts an N:M Mode A L4 relay forward rule (ADR-0010).
func (d *DB) CreateRelay(ctx context.Context, r *domain.RelayForward) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if r.Protocol == "" {
		r.Protocol = domain.RelayProtoUDP
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO relay_forwards (
			id, relay_node_id, target_node_id, protocol, listen_host, listen_port,
			target_port, region, label, is_default, enabled,
			rx_bytes, tx_bytes, last_rx_bytes, last_tx_bytes, packets,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, nullStr(r.RelayNodeID), r.TargetNodeID, string(r.Protocol), r.ListenHost,
		r.ListenPort, r.TargetPort, r.Region, r.Label, boolToInt(r.IsDefault),
		boolToInt(r.Enabled), r.RxBytes, r.TxBytes, r.LastRxBytes, r.LastTxBytes, r.Packets,
		formatTime(r.CreatedAt), formatTime(r.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetRelayByID fetches a relay forward by UUID.
func (d *DB) GetRelayByID(ctx context.Context, id string) (*domain.RelayForward, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, relay_node_id, target_node_id, protocol, listen_host, listen_port,
		       target_port, region, label, is_default, enabled,
		       rx_bytes, tx_bytes, last_rx_bytes, last_tx_bytes, packets,
		       created_at, updated_at
		FROM relay_forwards WHERE id = ?`, id)
	return scanRelay(row)
}

// ListRelays lists relay forwards (optionally filtered by targetNodeID).
func (d *DB) ListRelays(ctx context.Context, targetNodeID string) ([]domain.RelayForward, error) {
	query := `
		SELECT id, relay_node_id, target_node_id, protocol, listen_host, listen_port,
		       target_port, region, label, is_default, enabled,
		       rx_bytes, tx_bytes, last_rx_bytes, last_tx_bytes, packets,
		       created_at, updated_at
		FROM relay_forwards`
	var args []any
	if targetNodeID != "" {
		query += " WHERE target_node_id = ?"
		args = append(args, targetNodeID)
	}
	query += " ORDER BY is_default DESC, created_at ASC"

	rows, err := d.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RelayForward, 0)
	for rows.Next() {
		r, scanErr := scanRelay(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// UpdateRelay persists changes or telemetry counters on a relay forward.
func (d *DB) UpdateRelay(ctx context.Context, r *domain.RelayForward) error {
	r.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE relay_forwards SET
			relay_node_id = ?, target_node_id = ?, protocol = ?, listen_host = ?,
			listen_port = ?, target_port = ?, region = ?, label = ?,
			is_default = ?, enabled = ?, rx_bytes = ?, tx_bytes = ?,
			last_rx_bytes = ?, last_tx_bytes = ?, packets = ?, updated_at = ?
		WHERE id = ?`,
		nullStr(r.RelayNodeID), r.TargetNodeID, string(r.Protocol), r.ListenHost,
		r.ListenPort, r.TargetPort, r.Region, r.Label, boolToInt(r.IsDefault),
		boolToInt(r.Enabled), r.RxBytes, r.TxBytes, r.LastRxBytes, r.LastTxBytes,
		r.Packets, formatTime(r.UpdatedAt), r.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// DeleteRelay deletes a relay forward rule by UUID.
func (d *DB) DeleteRelay(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM relay_forwards WHERE id = ?", id)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

func scanRelay(s scanner) (*domain.RelayForward, error) {
	var (
		r                       domain.RelayForward
		relayNode               sql.NullString
		proto, created, updated string
		isDef, enabled          int
	)
	err := s.Scan(
		&r.ID, &relayNode, &r.TargetNodeID, &proto, &r.ListenHost, &r.ListenPort,
		&r.TargetPort, &r.Region, &r.Label, &isDef, &enabled,
		&r.RxBytes, &r.TxBytes, &r.LastRxBytes, &r.LastTxBytes, &r.Packets, &created, &updated,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	if relayNode.Valid && relayNode.String != "" {
		v := relayNode.String
		r.RelayNodeID = &v
	}
	r.Protocol = domain.RelayProtocol(proto)
	r.IsDefault = isDef != 0
	r.Enabled = enabled != 0
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	return &r, nil
}
