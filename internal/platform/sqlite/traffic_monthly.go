// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// AddPeerMonthlyTraffic atomically increments a peer's RX/TX counters for YYYY-MM (UTC).
func (d *DB) AddPeerMonthlyTraffic(ctx context.Context, peerID, month string, deltaRx, deltaTx int64) error {
	if deltaRx <= 0 && deltaTx <= 0 {
		return nil
	}
	now := formatTime(time.Now().UTC())
	_, err := d.writer.ExecContext(ctx, `
		INSERT INTO peer_traffic_monthly (peer_id, month, rx_bytes, tx_bytes, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(peer_id, month) DO UPDATE SET
			rx_bytes = CASE WHEN 9223372036854775807 - rx_bytes < excluded.rx_bytes THEN 9223372036854775807 ELSE rx_bytes + excluded.rx_bytes END,
			tx_bytes = CASE WHEN 9223372036854775807 - tx_bytes < excluded.tx_bytes THEN 9223372036854775807 ELSE tx_bytes + excluded.tx_bytes END,
			updated_at = excluded.updated_at`,
		peerID, month, max(deltaRx, 0), max(deltaTx, 0), now,
	)
	return mapSQLiteErr(err)
}

// ListPeerMonthlyTraffic returns RX/TX totals keyed by peer ID for the given YYYY-MM month.
func (d *DB) ListPeerMonthlyTraffic(ctx context.Context, month string) (map[string]domain.TrafficTotals, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT peer_id, rx_bytes, tx_bytes
		FROM peer_traffic_monthly
		WHERE month = ?`, month)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]domain.TrafficTotals)
	for rows.Next() {
		var (
			peerID string
			t      domain.TrafficTotals
		)
		if err := rows.Scan(&peerID, &t.RxBytes, &t.TxBytes); err != nil {
			return nil, err
		}
		out[peerID] = t
	}
	return out, rows.Err()
}

// ListUserMonthlyTraffic aggregates peer count and monthly RX/TX bytes per user ID for YYYY-MM.
func (d *DB) ListUserMonthlyTraffic(ctx context.Context, month string) (map[string]domain.TrafficTotals, error) {
	rows, err := d.reader.QueryContext(ctx, `
		SELECT p.user_id, COUNT(p.id), CAST(COALESCE(SUM(m.rx_bytes), 0) AS INTEGER), CAST(COALESCE(SUM(m.tx_bytes), 0) AS INTEGER)
		FROM peers p
		LEFT JOIN peer_traffic_monthly m ON m.peer_id = p.id AND m.month = ?
		WHERE p.device_type != 'infra'
		GROUP BY p.user_id`, month)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]domain.TrafficTotals)
	for rows.Next() {
		var (
			userID string
			t      domain.TrafficTotals
		)
		if err := rows.Scan(&userID, &t.PeerCount, &t.RxBytes, &t.TxBytes); err != nil {
			return nil, err
		}
		out[userID] = t
	}
	return out, rows.Err()
}
