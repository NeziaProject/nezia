// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// UpsertNodeInterface inserts or updates an interface on a multi-interface node.
// When iface.AllowedSources is nil on an existing interface, the previously stored ACL is preserved.
func (d *DB) UpsertNodeInterface(ctx context.Context, iface *domain.NodeInterface) error {
	if iface.ID == "" {
		iface.ID = uuid.NewString()
	}
	iface.UpdatedAt = time.Now().UTC()
	var aclVal sql.NullString
	if iface.AllowedSources != nil {
		if raw, mErr := json.Marshal(iface.AllowedSources); mErr == nil {
			aclVal = sql.NullString{String: string(raw), Valid: true}
		}
	}
	insertACL := "[]"
	if aclVal.Valid {
		insertACL = aclVal.String
	}
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO node_interfaces (
			id, node_id, name, protocol, engine, container_name, config_path,
			listen_port, subnet_prefix, server_pubkey, client_params, allowed_sources,
			adopted, is_primary, rx_bytes, tx_bytes, peer_count, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id, name) DO UPDATE SET
			protocol = excluded.protocol, engine = excluded.engine,
			container_name = excluded.container_name, config_path = excluded.config_path,
			listen_port = excluded.listen_port, subnet_prefix = excluded.subnet_prefix,
			server_pubkey = excluded.server_pubkey, client_params = excluded.client_params,
			allowed_sources = COALESCE(?, node_interfaces.allowed_sources),
			adopted = excluded.adopted, is_primary = excluded.is_primary,
			rx_bytes = excluded.rx_bytes, tx_bytes = excluded.tx_bytes,
			peer_count = excluded.peer_count, updated_at = excluded.updated_at`,
		iface.ID, iface.NodeID, iface.Name, string(iface.Protocol), string(iface.Engine),
		iface.ContainerName, iface.ConfigPath, iface.ListenPort, iface.SubnetPrefix,
		iface.ServerPubKey, rawJSONNull(iface.ClientParams), insertACL,
		boolToInt(iface.Adopted), boolToInt(iface.IsPrimary),
		iface.RxBytes, iface.TxBytes, iface.PeerCount, formatTime(iface.UpdatedAt),
		aclVal,
	)
	return mapSQLiteErr(err)
}

// ListNodeInterfaces returns all interfaces reported for nodeID.
func (d *DB) ListNodeInterfaces(ctx context.Context, nodeID string) ([]domain.NodeInterface, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT id, node_id, name, protocol, engine, container_name, config_path,
		       listen_port, subnet_prefix, server_pubkey, client_params, allowed_sources,
		       adopted, is_primary, rx_bytes, tx_bytes, peer_count, updated_at
		FROM node_interfaces WHERE node_id = ? ORDER BY is_primary DESC, name ASC`, nodeID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.NodeInterface, 0)
	for rows.Next() {
		var (
			ni                 domain.NodeInterface
			proto, eng, upd    string
			params, aclRaw     sql.NullString
			adopted, isPrimary int
		)
		if err := rows.Scan(
			&ni.ID, &ni.NodeID, &ni.Name, &proto, &eng, &ni.ContainerName, &ni.ConfigPath,
			&ni.ListenPort, &ni.SubnetPrefix, &ni.ServerPubKey, &params, &aclRaw,
			&adopted, &isPrimary, &ni.RxBytes, &ni.TxBytes, &ni.PeerCount, &upd,
		); err != nil {
			return nil, err
		}
		ni.Protocol = domain.Protocol(proto)
		ni.Engine = domain.DataplaneEngine(eng)
		ni.ClientParams = nullToRawJSON(params)
		if aclRaw.Valid && strings.TrimSpace(aclRaw.String) != "" {
			var cidrs []string
			if json.Unmarshal([]byte(aclRaw.String), &cidrs) == nil && len(cidrs) > 0 {
				ni.AllowedSources = cidrs
			}
		}
		ni.Adopted = adopted != 0
		ni.IsPrimary = isPrimary != 0
		ni.UpdatedAt = parseTime(upd)
		out = append(out, ni)
	}
	return out, rows.Err()
}

// PruneNodeInterfaces removes stale interface rows no longer present on nodeID.
func (d *DB) PruneNodeInterfaces(ctx context.Context, nodeID string, activeNames []string) error {
	if len(activeNames) == 0 {
		return nil
	}
	placeholders := strings.Repeat("?,", len(activeNames))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, 0, 1+len(activeNames))
	args = append(args, nodeID)
	for _, n := range activeNames {
		args = append(args, n)
	}
	_, err := d.writer.ExecContext(ctx,
		"DELETE FROM node_interfaces WHERE node_id = ? AND name NOT IN ("+placeholders+")",
		args...,
	)
	return mapSQLiteErr(err)
}
