// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var validContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// SourceOptions selects how the v1 PostgreSQL snapshot is loaded (zero-dependency).
type SourceOptions struct {
	FromJSON    string
	PGContainer string
	PGUser      string
	PGDatabase  string
	PGDSN       string
	DockerBin   string
	PsqlBin     string
}

// ExportSQL returns the single read-only PostgreSQL 17 query that serializes all
// Nezia v1 tables into a V1Snapshot JSON document.
func ExportSQL() string {
	return `SELECT json_build_object(
  'users', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT installation_uuid, api_key_hash, telegram_id, username, first_name, last_name,
           registered_at, is_admin, consecutive_rejections
    FROM users ORDER BY telegram_id
  ) t), '[]'::json),
  'admin_accounts', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, username, password_hash, telegram_id, totp_secret, is_active, created_at, last_login_at
    FROM admin_accounts ORDER BY id
  ) t), '[]'::json),
  'nodes', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, name, role::text AS role, endpoint, overlay_addr, status, created_at,
           desired_generation, reported_generation, health, last_seen_at, agent_version,
           poll_interval, agent_token_hash, awg_server_config, xray_server_config,
           awg_client_params, hardening_profile, last_audit
    FROM nodes ORDER BY id
  ) t), '[]'::json),
  'vpn_configs', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, user_id, user_uuid, node_id, client_id, profile_name, custom_name, vpn_uri,
           status::text AS status, expires_at, public_key, preshared_key, allowed_ips,
           pending_generation, traffic_rx, traffic_tx, last_rx_count, last_tx_count,
           last_handshake, awg_created_at, vless_created_at
    FROM vpn_configs ORDER BY id
  ) t), '[]'::json),
  'config_delivery_tokens', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, config_id, token_hash, created_by_admin_id, created_at, expires_at,
           revoked_at, access_count, last_accessed_at
    FROM config_delivery_tokens ORDER BY created_at
  ) t), '[]'::json),
  'relay_forwards', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, relay_node_id, target_node_id, protocol, listen_host, listen_port,
           target_port, region, label, is_default, enabled, bytes_in, bytes_out,
           last_bytes_in, last_bytes_out, packets_in, packets_out, created_at
    FROM relay_forwards ORDER BY id
  ) t), '[]'::json),
  'vpn_requests', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, user_id, user_uuid, protocol, requested_name, status::text AS status, requested_at
    FROM vpn_requests ORDER BY id
  ) t), '[]'::json),
  'tickets', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, user_id, user_uuid, topic, category, status::text AS status, created_at, updated_at
    FROM tickets ORDER BY id
  ) t), '[]'::json),
  'ticket_messages', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, ticket_id, sender_id, text, created_at
    FROM ticket_messages ORDER BY id
  ) t), '[]'::json),
  'traffic_snapshots', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, config_id, user_id, rx_bytes, tx_bytes, captured_at
    FROM traffic_snapshots ORDER BY captured_at, id
  ) t), '[]'::json),
  'audit_logs', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT id, admin_id, action, target_id, details, created_at
    FROM audit_logs ORDER BY id
  ) t), '[]'::json),
  'system_settings', COALESCE((SELECT json_agg(row_to_json(t)) FROM (
    SELECT key, value FROM system_settings ORDER BY key
  ) t), '[]'::json)
);
`
}

// LoadSnapshot loads a V1Snapshot from JSON, a Docker Postgres container, or a local psql DSN.
func LoadSnapshot(ctx context.Context, opts *SourceOptions) (*V1Snapshot, error) {
	if opts == nil {
		return nil, errors.New("migrate source options required")
	}
	if p := strings.TrimSpace(opts.FromJSON); p != "" {
		return LoadSnapshotJSON(p)
	}
	if ctr := strings.TrimSpace(opts.PGContainer); ctr != "" {
		return loadFromDockerContainer(ctx, ctr, opts)
	}
	if dsn := strings.TrimSpace(opts.PGDSN); dsn != "" {
		return loadFromLocalPSQL(ctx, dsn, opts)
	}
	return nil, errors.New("specify one source: --from-json, --pg-container, or --pg-dsn")
}

func loadFromDockerContainer(ctx context.Context, container string, opts *SourceOptions) (*V1Snapshot, error) {
	if !validContainerName.MatchString(container) {
		return nil, fmt.Errorf("invalid docker container name %q", container)
	}
	dockerBin := opts.DockerBin
	if dockerBin == "" {
		dockerBin = "docker"
	}
	pgUser := strings.TrimSpace(opts.PGUser)
	if pgUser == "" {
		pgUser = "postgres"
	}
	pgDB := strings.TrimSpace(opts.PGDatabase)
	if pgDB == "" {
		pgDB = "nezia"
	}
	args := []string{
		"exec", "-i", container,
		"psql", "-X", "-q", "-t", "-A", "-v", "ON_ERROR_STOP=1",
		"-U", pgUser, "-d", pgDB,
	}
	return runPSQLCommand(ctx, dockerBin, args)
}

func loadFromLocalPSQL(ctx context.Context, dsn string, opts *SourceOptions) (*V1Snapshot, error) {
	psqlBin := opts.PsqlBin
	if psqlBin == "" {
		psqlBin = "psql"
	}
	args := []string{"-X", "-q", "-t", "-A", "-v", "ON_ERROR_STOP=1", "-d", dsn}
	return runPSQLCommand(ctx, psqlBin, args)
}

func runPSQLCommand(ctx context.Context, bin string, args []string) (*V1Snapshot, error) {
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // bin/args are operator-supplied migration tools with validated container name
	cmd.Stdin = strings.NewReader(ExportSQL())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("export v1 postgres via %s: %w: %s", bin, err, msg)
		}
		return nil, fmt.Errorf("export v1 postgres via %s: %w", bin, err)
	}
	raw := bytes.TrimSpace(stdout.Bytes())
	if len(raw) == 0 {
		return nil, fmt.Errorf("export v1 postgres via %s returned empty output", bin)
	}
	return ParseSnapshot(raw)
}
