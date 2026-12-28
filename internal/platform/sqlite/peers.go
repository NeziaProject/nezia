// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// CreatePeer inserts a VPN peer/config record (enforcing active IP uniqueness).
func (d *DB) CreatePeer(ctx context.Context, p *domain.Peer) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	if p.InterfaceName == "" {
		p.InterfaceName = "awg0"
	}
	if p.Protocol == "" {
		p.Protocol = domain.ProtocolAWG
	}
	if p.Status == "" {
		p.Status = domain.PeerStatusActive
	}
	if p.Origin == "" {
		p.Origin = domain.PeerOriginManaged
	}
	if p.DeviceType == "" {
		p.DeviceType = domain.DeviceStandard
	}

	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO peers (
			id, user_id, node_id, interface_name, protocol, client_id, name,
			status, origin, device_type, public_key, preshared_key, allowed_ips,
			routed_cidrs, vpn_uri, raw_conf, pending_generation,
			protocol_profile, params_hash,
			traffic_rx, traffic_tx, last_rx_count, last_tx_count,
			last_handshake_at, expires_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.UserID, p.NodeID, p.InterfaceName, string(p.Protocol), p.ClientID, p.Name,
		string(p.Status), string(p.Origin), string(p.DeviceType), p.PublicKey, p.PresharedKey,
		p.AllowedIPs, p.RoutedCIDRs, p.VPNURI, p.RawConf, p.PendingGeneration,
		p.ProtocolProfile, p.ParamsHash,
		p.TrafficRx, p.TrafficTx, p.LastRxCount, p.LastTxCount,
		formatTimePtr(p.LastHandshakeAt), formatTimePtr(p.ExpiresAt),
		formatTime(p.CreatedAt), formatTime(p.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

// GetPeerByID fetches a peer by UUID.
func (d *DB) GetPeerByID(ctx context.Context, id string) (*domain.Peer, error) {
	row := d.reader.QueryRowContext(ctx, peerSelectCols+" WHERE id = ?", id)
	return scanPeer(row)
}

// GetPeerByNodeClientID fetches a peer by (node_id, client_id).
func (d *DB) GetPeerByNodeClientID(ctx context.Context, nodeID, clientID string) (*domain.Peer, error) {
	row := d.reader.QueryRowContext(ctx, peerSelectCols+" WHERE node_id = ? AND client_id = ?", nodeID, clientID)
	return scanPeer(row)
}

// ListPeers returns filtered, paginated peers and total match count.
// Passing Limit < 0 returns all matching peers (used internally by BuildDesiredState, H-19).
func (d *DB) ListPeers(ctx context.Context, f *store.PeerFilter) ([]domain.Peer, int, error) {
	if f == nil {
		f = &store.PeerFilter{}
	}
	unlimited := f.Limit < 0
	limit := f.Limit
	if !unlimited && (limit <= 0 || limit > 500) {
		limit = 100
	}
	conds := make([]string, 0, 5)
	args := make([]any, 0, 7)
	if f.NodeID != "" {
		conds = append(conds, "node_id = ?")
		args = append(args, f.NodeID)
	}
	if f.UserID != "" {
		conds = append(conds, "user_id = ?")
		args = append(args, f.UserID)
	}
	if f.InterfaceName != "" {
		conds = append(conds, "interface_name = ?")
		args = append(args, f.InterfaceName)
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, string(f.Status))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(name LIKE ? OR allowed_ips LIKE ? OR public_key LIKE ?)")
		args = append(args, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := d.reader.QueryRowContext(ctx, "SELECT COUNT(1) FROM peers"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	var (
		rows *sql.Rows
		err  error
		capN = limit
	)
	if unlimited {
		capN = max(total, 0)
		rows, err = d.reader.QueryContext(ctx, peerSelectCols+where+" ORDER BY created_at DESC", args...)
	} else {
		qArgs := append(append([]any(nil), args...), limit, f.Offset)
		rows, err = d.reader.QueryContext(ctx, peerSelectCols+where+" ORDER BY created_at DESC LIMIT ? OFFSET ?", qArgs...)
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Peer, 0, capN)
	for rows.Next() {
		p, scanErr := scanPeer(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *p)
	}
	return out, total, rows.Err()
}

// ListUsedAllowedIPs returns occupied tunnel IPs on (nodeID, ifaceName).
func (d *DB) ListUsedAllowedIPs(ctx context.Context, nodeID, ifaceName string) ([]string, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT allowed_ips FROM peers
		WHERE node_id = ? AND interface_name = ? AND allowed_ips != ''
		  AND status IN ('active', 'provisioning', 'disabled')`, nodeID, ifaceName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]string, 0)
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

// UpdatePeer persists changes to a peer record.
func (d *DB) UpdatePeer(ctx context.Context, p *domain.Peer) error {
	p.UpdatedAt = time.Now().UTC()
	res, err := d.writer.ExecContext(ctx, `
		UPDATE peers SET
			user_id = ?, node_id = ?, interface_name = ?, protocol = ?, client_id = ?,
			name = ?, status = ?, origin = ?, device_type = ?, public_key = ?,
			preshared_key = ?, allowed_ips = ?, routed_cidrs = ?, vpn_uri = ?, raw_conf = ?,
			pending_generation = ?, protocol_profile = ?, params_hash = ?,
			traffic_rx = ?, traffic_tx = ?, last_rx_count = ?, last_tx_count = ?,
			last_handshake_at = ?, expires_at = ?, updated_at = ?
		WHERE id = ?`,
		p.UserID, p.NodeID, p.InterfaceName, string(p.Protocol), p.ClientID,
		p.Name, string(p.Status), string(p.Origin), string(p.DeviceType), p.PublicKey,
		p.PresharedKey, p.AllowedIPs, p.RoutedCIDRs, p.VPNURI, p.RawConf,
		p.PendingGeneration, p.ProtocolProfile, p.ParamsHash,
		p.TrafficRx, p.TrafficTx, p.LastRxCount, p.LastTxCount,
		formatTimePtr(p.LastHandshakeAt), formatTimePtr(p.ExpiresAt), formatTime(p.UpdatedAt), p.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

// DeletePeer removes a peer record by UUID.
func (d *DB) DeletePeer(ctx context.Context, id string) error {
	res, err := d.writer.ExecContext(ctx, "DELETE FROM peers WHERE id = ?", id)
	if err != nil {
		return mapSQLiteErr(err)
	}
	return checkRowsAffected(res)
}

const peerSelectCols = `
	SELECT id, user_id, node_id, interface_name, protocol, client_id, name,
	       status, origin, device_type, public_key, preshared_key, allowed_ips,
	       routed_cidrs, vpn_uri, raw_conf, pending_generation,
	       protocol_profile, params_hash,
	       traffic_rx, traffic_tx, last_rx_count, last_tx_count,
	       last_handshake_at, expires_at, created_at, updated_at
	FROM peers`

func scanPeer(s scanner) (*domain.Peer, error) {
	var (
		p                                            domain.Peer
		proto, status, origin, devType, created, upd string
		hs, exp                                      sql.NullString
	)
	err := s.Scan(
		&p.ID, &p.UserID, &p.NodeID, &p.InterfaceName, &proto, &p.ClientID, &p.Name,
		&status, &origin, &devType, &p.PublicKey, &p.PresharedKey, &p.AllowedIPs,
		&p.RoutedCIDRs, &p.VPNURI, &p.RawConf, &p.PendingGeneration,
		&p.ProtocolProfile, &p.ParamsHash,
		&p.TrafficRx, &p.TrafficTx, &p.LastRxCount, &p.LastTxCount,
		&hs, &exp, &created, &upd,
	)
	if err != nil {
		return nil, mapSQLiteErr(err)
	}
	p.Protocol = domain.Protocol(proto)
	p.Status = domain.PeerStatus(status)
	p.Origin = domain.PeerOrigin(origin)
	p.DeviceType = domain.DeviceType(devType)
	p.LastHandshakeAt = parseTimePtr(hs)
	p.ExpiresAt = parseTimePtr(exp)
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(upd)
	return &p, nil
}
