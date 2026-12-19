// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver for verification and WAL checkpointing

	"github.com/NeziaProject/nezia/internal/core/auth"
)

// VerifyDatabase runs SQLite integrity/FK checks, exact row-count & traffic-sum assertions,
// and cryptographic verification of Argon2id hashes and AES-256-GCM sealed TOTP secrets.
func VerifyDatabase(ctx context.Context, dbPath string, plan *V2Plan, sealer *auth.Sealer) error {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("open sqlite for verify: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := checkSQLitePragmas(ctx, db); err != nil {
		return err
	}
	if err := checkTableCounts(ctx, db, plan); err != nil {
		return err
	}
	if err := checkTrafficTotals(ctx, db, plan); err != nil {
		return err
	}
	if err := checkAdminCredentials(ctx, db, sealer); err != nil {
		return err
	}
	return checkNodeGenerations(ctx, db, plan)
}

func checkSQLitePragmas(ctx context.Context, db *sql.DB) error {
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return fmt.Errorf("pragma integrity_check: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(integrity), "ok") {
		return fmt.Errorf("sqlite integrity_check returned %q", integrity)
	}

	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("pragma foreign_key_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		var tbl, parent string
		var rowID, fkid sql.NullInt64
		_ = rows.Scan(&tbl, &rowID, &parent, &fkid)
		return fmt.Errorf("foreign key violation in table %q referencing %q (rowid=%d)", tbl, parent, rowID.Int64)
	}
	return rows.Err()
}

func checkTableCounts(ctx context.Context, db *sql.DB, plan *V2Plan) error {
	checks := []struct {
		table string
		want  int
	}{
		{"users", len(plan.Users)},
		{"admin_accounts", len(plan.Admins)},
		{"nodes", len(plan.Nodes)},
		{"node_interfaces", len(plan.NodeInterfaces)},
		{"relay_forwards", len(plan.Relays)},
		{"peers", len(plan.Peers)},
		{"delivery_tokens", len(plan.DeliveryTokens)},
		{"vpn_requests", len(plan.Requests)},
		{"tickets", len(plan.Tickets)},
		{"ticket_messages", len(plan.TicketMessages)},
		{"traffic_snapshots", len(plan.TrafficSnapshots)},
		{"audit_logs", len(plan.AuditLogs)},
		{"system_settings", len(plan.Settings)},
	}
	for _, c := range checks {
		var got int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(1) FROM "+c.table).Scan(&got); err != nil {
			return fmt.Errorf("count %s: %w", c.table, err)
		}
		if got != c.want {
			return fmt.Errorf("table %s count mismatch: got %d, want %d", c.table, got, c.want)
		}
	}
	return nil
}

func checkTrafficTotals(ctx context.Context, db *sql.DB, plan *V2Plan) error {
	var wantPeerRx, wantPeerTx int64
	for i := range plan.Peers {
		wantPeerRx += plan.Peers[i].TrafficRx
		wantPeerTx += plan.Peers[i].TrafficTx
	}
	var gotPeerRx, gotPeerTx int64
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(SUM(traffic_rx), 0), COALESCE(SUM(traffic_tx), 0) FROM peers").Scan(&gotPeerRx, &gotPeerTx); err != nil {
		return fmt.Errorf("sum peer traffic: %w", err)
	}
	if gotPeerRx != wantPeerRx || gotPeerTx != wantPeerTx {
		return fmt.Errorf("peer traffic sum mismatch: got (%d,%d), want (%d,%d)", gotPeerRx, gotPeerTx, wantPeerRx, wantPeerTx)
	}

	var wantRelayRx, wantRelayTx int64
	for i := range plan.Relays {
		wantRelayRx += plan.Relays[i].RxBytes
		wantRelayTx += plan.Relays[i].TxBytes
	}
	var gotRelayRx, gotRelayTx int64
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(SUM(rx_bytes), 0), COALESCE(SUM(tx_bytes), 0) FROM relay_forwards").Scan(&gotRelayRx, &gotRelayTx); err != nil {
		return fmt.Errorf("sum relay traffic: %w", err)
	}
	if gotRelayRx != wantRelayRx || gotRelayTx != wantRelayTx {
		return fmt.Errorf("relay traffic sum mismatch: got (%d,%d), want (%d,%d)", gotRelayRx, gotRelayTx, wantRelayRx, wantRelayTx)
	}
	return nil
}

func checkAdminCredentials(ctx context.Context, db *sql.DB, sealer *auth.Sealer) error {
	rows, err := db.QueryContext(ctx, "SELECT username, password_hash, totp_secret_enc, totp_enabled FROM admin_accounts")
	if err != nil {
		return fmt.Errorf("query migrated admins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var uname, pwHash, totpEnc string
		var totpOn int
		if err := rows.Scan(&uname, &pwHash, &totpEnc, &totpOn); err != nil {
			return fmt.Errorf("scan admin: %w", err)
		}
		if !strings.HasPrefix(pwHash, "$argon2id$") {
			return fmt.Errorf("admin %q invalid argon2id hash", uname)
		}
		if totpOn != 0 {
			if sealer == nil {
				return fmt.Errorf("admin %q has sealed TOTP but no sealer provided for verify", uname)
			}
			plain, err := sealer.Open(totpEnc)
			if err != nil || strings.TrimSpace(plain) == "" {
				return fmt.Errorf("admin %q TOTP secret failed AES-256-GCM decryption check", uname)
			}
		}
	}
	return rows.Err()
}

func checkNodeGenerations(ctx context.Context, db *sql.DB, plan *V2Plan) error {
	for i := range plan.Nodes {
		want := &plan.Nodes[i]
		var gotDesired, gotReported int64
		var gotHash string
		err := db.QueryRowContext(ctx,
			"SELECT desired_generation, reported_generation, agent_token_hash FROM nodes WHERE id = ?",
			want.ID,
		).Scan(&gotDesired, &gotReported, &gotHash)
		if err != nil {
			return fmt.Errorf("verify node %s: %w", want.Name, err)
		}
		if gotDesired != want.DesiredGeneration || gotReported != want.ReportedGeneration || gotHash != want.AgentTokenHash {
			return fmt.Errorf("node %s state mismatch after write", want.Name)
		}
	}
	return nil
}

func checkpointAndCleanWAL(ctx context.Context, dbPath string) error {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("open sqlite for wal checkpoint: %w", err)
	}
	_, cpErr := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	closeErr := db.Close()
	if cpErr != nil {
		return fmt.Errorf("wal checkpoint: %w", cpErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close after checkpoint: %w", closeErr)
	}
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	return nil
}

func cleanupTemp(tmpPath string) {
	_ = os.Remove(tmpPath)
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
