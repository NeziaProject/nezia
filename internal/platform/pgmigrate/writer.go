// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// ApplyOptions controls writing and verifying the target SQLite database.
type ApplyOptions struct {
	DataDir string
	DryRun  bool
	Force   bool
}

// LoadOrCreateSealer reads or initializes <dataDir>/master.key (0600) for AES-256-GCM sealing.
func LoadOrCreateSealer(dataDir string, createIfMissing bool) (*auth.Sealer, error) {
	keyPath := filepath.Join(dataDir, "master.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		key, decErr := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr == nil && len(key) == auth.MasterKeySize {
			return auth.NewSealer(key)
		}
		return nil, fmt.Errorf("invalid master.key at %s", keyPath)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read master.key: %w", err)
	}
	key, err := auth.GenerateMasterKey()
	if err != nil {
		return nil, err
	}
	if createIfMissing {
		if err := os.MkdirAll(dataDir, 0o750); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
		enc := base64.RawStdEncoding.EncodeToString(key) + "\n"
		if err := os.WriteFile(keyPath, []byte(enc), 0o600); err != nil {
			return nil, fmt.Errorf("write master.key: %w", err)
		}
	}
	return auth.NewSealer(key)
}

// Apply writes plan into a staging SQLite database, verifies integrity, and swaps it atomically.
func Apply(ctx context.Context, plan *V2Plan, sealer *auth.Sealer, opts ApplyOptions) (*Report, error) {
	if opts.DataDir == "" {
		opts.DataDir = "/var/lib/nezia"
	}
	targetPath := filepath.Join(opts.DataDir, "nezia.db")
	rep := buildReport(plan, targetPath, opts.DryRun)
	if opts.DryRun {
		return rep, nil
	}

	if err := os.MkdirAll(opts.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", opts.DataDir, err)
	}
	if _, err := os.Stat(targetPath); err == nil {
		if !opts.Force {
			return nil, fmt.Errorf("target database %s already exists (re-run with --force to back up and replace)", targetPath)
		}
		bkpPath := fmt.Sprintf("%s.pre-migrate.%s.bak", targetPath, time.Now().UTC().Format("20060102-150405"))
		if err := copyFile(targetPath, bkpPath, 0o600); err != nil {
			return nil, fmt.Errorf("backup existing sqlite db: %w", err)
		}
		rep.BackupPath = bkpPath
	}

	tmpPath := targetPath + ".migrating"
	cleanupTemp(tmpPath)
	defer cleanupTemp(tmpPath)

	db, err := sqlite.Open(ctx, tmpPath)
	if err != nil {
		return nil, fmt.Errorf("open staging sqlite %s: %w", tmpPath, err)
	}
	if err := writePlan(ctx, db, plan); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("close staging sqlite: %w", err)
	}

	if err := VerifyDatabase(ctx, tmpPath, plan, sealer); err != nil {
		return nil, fmt.Errorf("post-migration verification failed: %w", err)
	}
	rep.Verified = true

	if err := checkpointAndCleanWAL(ctx, tmpPath); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpPath, 0o640); err != nil {
		return nil, fmt.Errorf("chmod staging sqlite: %w", err)
	}
	_ = os.Remove(targetPath + "-wal")
	_ = os.Remove(targetPath + "-shm")
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return nil, fmt.Errorf("atomic swap sqlite database: %w", err)
	}
	return rep, nil
}

func writePlan(ctx context.Context, db *sqlite.DB, plan *V2Plan) error {
	for i := range plan.Users {
		u := plan.Users[i]
		if err := db.CreateUser(ctx, &u); err != nil {
			return fmt.Errorf("insert user %s: %w", u.ID, err)
		}
	}
	for i := range plan.Admins {
		a := plan.Admins[i]
		if err := db.CreateAdmin(ctx, &a); err != nil {
			return fmt.Errorf("insert admin %s: %w", a.Username, err)
		}
	}
	for i := range plan.Nodes {
		n := plan.Nodes[i]
		if err := db.CreateNode(ctx, &n); err != nil {
			return fmt.Errorf("insert node %s: %w", n.Name, err)
		}
	}
	for i := range plan.NodeInterfaces {
		ni := plan.NodeInterfaces[i]
		if err := db.UpsertNodeInterface(ctx, &ni); err != nil {
			return fmt.Errorf("insert node_interface %s/%s: %w", ni.NodeID, ni.Name, err)
		}
	}
	for i := range plan.Relays {
		r := plan.Relays[i]
		if err := db.CreateRelay(ctx, &r); err != nil {
			return fmt.Errorf("insert relay %s: %w", r.Label, err)
		}
	}
	return writePlanSecondary(ctx, db, plan)
}

func writePlanSecondary(ctx context.Context, db *sqlite.DB, plan *V2Plan) error {
	for i := range plan.Peers {
		p := plan.Peers[i]
		if err := db.CreatePeer(ctx, &p); err != nil {
			return fmt.Errorf("insert peer %s (%s): %w", p.Name, p.ClientID, err)
		}
	}
	for i := range plan.DeliveryTokens {
		t := plan.DeliveryTokens[i]
		if err := db.CreateDeliveryToken(ctx, &t); err != nil {
			return fmt.Errorf("insert delivery_token %s: %w", t.ID, err)
		}
	}
	for i := range plan.Requests {
		r := plan.Requests[i]
		if err := db.CreateRequest(ctx, &r); err != nil {
			return fmt.Errorf("insert request %s: %w", r.ID, err)
		}
	}
	for i := range plan.Tickets {
		t := plan.Tickets[i]
		if err := db.CreateTicket(ctx, &t, nil); err != nil {
			return fmt.Errorf("insert ticket %s: %w", t.ID, err)
		}
	}
	for i := range plan.TicketMessages {
		m := plan.TicketMessages[i]
		if err := db.AddTicketMessage(ctx, &m); err != nil {
			return fmt.Errorf("insert ticket_message %s: %w", m.ID, err)
		}
	}
	for i := range plan.TrafficSnapshots {
		s := plan.TrafficSnapshots[i]
		if err := db.InsertTrafficSnapshot(ctx, &s); err != nil {
			return fmt.Errorf("insert traffic_snapshot: %w", err)
		}
	}
	for i := range plan.AuditLogs {
		a := plan.AuditLogs[i]
		if err := db.InsertAuditLog(ctx, &a); err != nil {
			return fmt.Errorf("insert audit_log: %w", err)
		}
	}
	for i := range plan.Settings {
		s := plan.Settings[i]
		if err := db.UpsertSetting(ctx, &s); err != nil {
			return fmt.Errorf("upsert setting %s: %w", s.Key, err)
		}
	}
	return nil
}
