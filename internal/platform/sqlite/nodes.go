// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CreateNode inserts a new fleet node record.
func (d *DB) CreateNode(ctx context.Context, n *domain.Node) error {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now
	}
	n.UpdatedAt = now
	if n.Role == "" {
		n.Role = domain.NodeRoleStandalone
	}
	if n.Status == "" {
		n.Status = domain.NodeStatusActive
	}
	if n.Engine == "" {
		n.Engine = domain.EngineAuto
	}
	if n.PollIntervalSec <= 0 {
		n.PollIntervalSec = 30
	}

	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO nodes (
			id, owner_id, name, role, status, engine, safe_merge, endpoint, agent_token_hash,
			agent_version, poll_interval_sec, desired_generation, reported_generation,
			hardening_profile, awg_server_config, awg_client_params, xray_server_config,
			last_audit, telemetry, last_seen_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.OwnerID, n.Name, string(n.Role), string(n.Status), string(n.Engine),
		boolToInt(n.SafeMerge), n.Endpoint, n.AgentTokenHash, n.AgentVersion,
		n.PollIntervalSec, n.DesiredGeneration, n.ReportedGeneration, n.HardeningProfile,
		rawJSONNull(n.AWGServerConfig), rawJSONNull(n.AWGClientParams), rawJSONNull(n.XrayServerConfig),
		rawJSONNull(n.LastAudit), rawJSONNull(n.Telemetry), formatTimePtr(n.LastSeenAt),
		formatTime(n.CreatedAt), formatTime(n.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetNodeByID fetches a node by UUID.
func (d *DB) GetNodeByID(ctx context.Context, id string) (*domain.Node, error) {
	return d.getNodeWhere(ctx, "id = ?", id)
}

// GetNodeByName fetches a node by unique name.
func (d *DB) GetNodeByName(ctx context.Context, name string) (*domain.Node, error) {
	return d.getNodeWhere(ctx, "name = ?", name)
}

// GetNodeByTokenHash fetches a node by SHA-256 agent token hash.
func (d *DB) GetNodeByTokenHash(ctx context.Context, tokenHash string) (*domain.Node, error) {
	return d.getNodeWhere(ctx, "agent_token_hash = ?", tokenHash)
}

func (d *DB) getNodeWhere(ctx context.Context, clause string, arg any) (*domain.Node, error) {
	row := d.reader.QueryRowContext(ctx, `
		SELECT id, owner_id, name, role, status, engine, safe_merge, endpoint, agent_token_hash,
		       agent_version, poll_interval_sec, desired_generation, reported_generation,
		       hardening_profile, awg_server_config, awg_client_params, xray_server_config,
		       last_audit, telemetry, last_seen_at, created_at, updated_at
		FROM nodes WHERE `+clause, arg)
	return scanNode(row)
}

// ListNodes returns all enrolled fleet nodes ordered by creation time.
func (d *DB) ListNodes(ctx context.Context) ([]domain.Node, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT id, owner_id, name, role, status, engine, safe_merge, endpoint, agent_token_hash,
		       agent_version, poll_interval_sec, desired_generation, reported_generation,
		       hardening_profile, awg_server_config, awg_client_params, xray_server_config,
		       last_audit, telemetry, last_seen_at, created_at, updated_at
		FROM nodes ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Node, 0)
	for rows.Next() {
		n, scanErr := scanNode(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

// UpdateNode persists updates to a node record while never regressing desired_generation (C-09).
func (d *DB) UpdateNode(ctx context.Context, n *domain.Node) error {
	n.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE nodes SET
			owner_id = ?, name = ?, role = ?, status = ?, engine = ?, safe_merge = ?,
			endpoint = ?, agent_token_hash = ?, agent_version = ?, poll_interval_sec = ?,
			desired_generation = MAX(desired_generation, ?), reported_generation = MAX(reported_generation, ?),
			hardening_profile = ?, awg_server_config = ?, awg_client_params = ?, xray_server_config = ?,
			last_audit = ?, telemetry = ?, last_seen_at = ?, updated_at = ?
		WHERE id = ?`,
		n.OwnerID, n.Name, string(n.Role), string(n.Status), string(n.Engine), boolToInt(n.SafeMerge),
		n.Endpoint, n.AgentTokenHash, n.AgentVersion, n.PollIntervalSec,
		n.DesiredGeneration, n.ReportedGeneration, n.HardeningProfile,
		rawJSONNull(n.AWGServerConfig), rawJSONNull(n.AWGClientParams), rawJSONNull(n.XrayServerConfig),
		rawJSONNull(n.LastAudit), rawJSONNull(n.Telemetry), formatTimePtr(n.LastSeenAt),
		formatTime(n.UpdatedAt), n.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// UpdateNodeReport atomically updates heartbeat/audit/reported_generation without touching desired_generation (C-09).
func (d *DB) UpdateNodeReport(ctx context.Context, nodeID string, status domain.NodeStatus, reportedGen int64, lastAudit json.RawMessage, lastSeen time.Time) error {
	nowStr := formatTime(time.Now().UTC())
	res, err := d.writer.ExecContext(ctx, `
		UPDATE nodes SET
			status = ?,
			reported_generation = MAX(reported_generation, ?),
			last_audit = COALESCE(?, last_audit),
			last_seen_at = ?,
			updated_at = ?
		WHERE id = ?`,
		string(status), reportedGen, rawJSONNull(lastAudit), formatTime(lastSeen), nowStr, nodeID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// UpdateNodeStatus atomically updates only node status without racing desired_generation (C-09).
func (d *DB) UpdateNodeStatus(ctx context.Context, nodeID string, status domain.NodeStatus) error {
	res, err := d.writer.ExecContext(ctx, `
		UPDATE nodes SET status = ?, updated_at = ? WHERE id = ?`,
		string(status), formatTime(time.Now().UTC()), nodeID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// BumpNodeGeneration atomically increments desired_generation inside BEGIN IMMEDIATE.
func (d *DB) BumpNodeGeneration(ctx context.Context, nodeID string) (int64, error) {
	var nextGen int64
	err := d.withWriteTx(ctx, func(conn *sql.Conn) error {
		nowStr := formatTime(time.Now().UTC())
		err := conn.QueryRowContext(ctx, `
			UPDATE nodes
			SET desired_generation = desired_generation + 1, updated_at = ?
			WHERE id = ?
			RETURNING desired_generation`, nowStr, nodeID,
		).Scan(&nextGen)
		return mapSQLiteErr(err)
	})
	return nextGen, err
}

// DeleteNode deletes a node and cascades owned interfaces/peers/relays.
func (d *DB) DeleteNode(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM nodes WHERE id = ?", id)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

func scanNode(s scanner) (*domain.Node, error) {
	var (
		n                                                   domain.Node
		role, status, engine, created, updated              string
		safeMerge                                           int
		awgSrv, awgCli, xraySrv, audit, telemetry, lastSeen sql.NullString
	)
	err := s.Scan(
		&n.ID, &n.OwnerID, &n.Name, &role, &status, &engine, &safeMerge, &n.Endpoint,
		&n.AgentTokenHash, &n.AgentVersion, &n.PollIntervalSec, &n.DesiredGeneration,
		&n.ReportedGeneration, &n.HardeningProfile, &awgSrv, &awgCli, &xraySrv,
		&audit, &telemetry, &lastSeen, &created, &updated,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	n.Role = domain.NodeRole(role)
	n.Status = domain.NodeStatus(status)
	n.Engine = domain.DataplaneEngine(engine)
	n.SafeMerge = safeMerge != 0
	n.AWGServerConfig = nullToRawJSON(awgSrv)
	n.AWGClientParams = nullToRawJSON(awgCli)
	n.XrayServerConfig = nullToRawJSON(xraySrv)
	n.LastAudit = nullToRawJSON(audit)
	n.Telemetry = nullToRawJSON(telemetry)
	n.LastSeenAt = parseTimePtr(lastSeen)
	n.CreatedAt = parseTime(created)
	n.UpdatedAt = parseTime(updated)
	return &n, nil
}
