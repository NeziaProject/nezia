// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/platform/pgmigrate"
)

// RunMigratePG executes `nezia migrate-pg` (v1 PostgreSQL 17 -> v2 SQLite, zero-deps).
func RunMigratePG(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia migrate-pg", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dataDir := fs.String("data-dir", migrateEnvOr("NEZIA_DATA_DIR", "/var/lib/nezia"), "Target Nezia 2.0 data directory")
	fromJSON := fs.String("from-json", "", "Path to a v1 JSON snapshot exported with --export-sql")
	pgContainer := fs.String("pg-container", "", "Docker container running v1 PostgreSQL 17 (e.g. nezia-postgres)")
	pgUser := fs.String("pg-user", migrateEnvOr("PGUSER", "postgres"), "PostgreSQL user for --pg-container")
	pgDB := fs.String("pg-db", migrateEnvOr("PGDATABASE", "nezia"), "PostgreSQL database name for --pg-container")
	pgDSN := fs.String("pg-dsn", os.Getenv("NEZIA_PG_DSN"), "PostgreSQL DSN for local psql (prefer NEZIA_PG_DSN env)")
	exportSQL := fs.Bool("export-sql", false, "Print the read-only PostgreSQL 17 JSON export query and exit")
	botTokenEnv := fs.String("bot-token-env", "", "Optional env var holding v1 Telegram bot token to seal into SQLite")
	botAdminIDs := fs.String("bot-admin-ids", "", "Optional comma-separated Telegram admin IDs to store in SQLite")
	dryRun := fs.Bool("dry-run", false, "Transform and validate without writing SQLite files")
	force := fs.Bool("force", false, "Back up and replace an existing nezia.db")
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON report")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *exportSQL {
		_, _ = io.WriteString(stdout, pgmigrate.ExportSQL())
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	snap, err := pgmigrate.LoadSnapshot(ctx, &pgmigrate.SourceOptions{
		FromJSON:    *fromJSON,
		PGContainer: *pgContainer,
		PGUser:      *pgUser,
		PGDatabase:  *pgDB,
		PGDSN:       *pgDSN,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate-pg: load v1 snapshot: %v\n", err)
		return 1
	}

	sealer, err := pgmigrate.LoadOrCreateSealer(*dataDir, !*dryRun)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate-pg: load master key: %v\n", err)
		return 1
	}

	var botToken string
	if envName := strings.TrimSpace(*botTokenEnv); envName != "" {
		botToken = strings.TrimSpace(os.Getenv(envName))
		if botToken == "" {
			_, _ = fmt.Fprintf(stderr, "migrate-pg: env var %s is empty\n", envName)
			return 2
		}
	}

	plan, err := pgmigrate.Transform(snap, sealer, pgmigrate.TransformOptions{
		BotToken:    botToken,
		BotAdminIDs: *botAdminIDs,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate-pg: transform v1 data: %v\n", err)
		return 1
	}

	rep, err := pgmigrate.Apply(ctx, plan, sealer, pgmigrate.ApplyOptions{
		DataDir: *dataDir,
		DryRun:  *dryRun,
		Force:   *force,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate-pg: apply to sqlite: %v\n", err)
		return 1
	}

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			_, _ = fmt.Fprintf(stderr, "migrate-pg: encode json report: %v\n", err)
			return 1
		}
		return 0
	}

	printMigrateReport(stdout, rep)
	return 0
}

func printMigrateReport(w io.Writer, rep *pgmigrate.Report) {
	p := NewPrinter(w)
	mode := "APPLIED & VERIFIED"
	if rep.DryRun {
		mode = "DRY-RUN (no files written)"
	}
	p.Banner("Migration v1 PG17 -> v2 SQLite", mode)
	p.KV("Target SQLite", rep.TargetDBPath)
	if rep.BackupPath != "" {
		p.KV("Backup", rep.BackupPath)
	}
	p.KV("Users (UUID PK)", strconv.Itoa(rep.Counts.Users))
	p.KV("Web Admins", fmt.Sprintf("%d (Argon2id preserved)", rep.Counts.Admins))
	p.KV("Nodes / Ifaces", fmt.Sprintf("%d / %d", rep.Counts.Nodes, rep.Counts.NodeInterfaces))
	p.KV("Peers", fmt.Sprintf("%d active / %d total", rep.Counts.ActivePeers, rep.Counts.Peers))
	p.KV("Delivery Links", fmt.Sprintf("%d (/sub tokens preserved)", rep.Counts.DeliveryTokens))
	p.KV("L4 Relays", strconv.Itoa(rep.Counts.Relays))
	p.KV("Requests / Tickets", fmt.Sprintf("%d / %d (%d msgs)", rep.Counts.Requests, rep.Counts.Tickets, rep.Counts.TicketMessages))
	p.KV("Snapshots / Audit", fmt.Sprintf("%d / %d (settings=%d)", rep.Counts.TrafficSnapshots, rep.Counts.AuditLogs, rep.Counts.Settings))
	p.KV("Peer Traffic", fmt.Sprintf("rx=%d B  tx=%d B", rep.TotalPeerRx, rep.TotalPeerTx))
	if rep.TotalRelayRx > 0 || rep.TotalRelayTx > 0 {
		p.KV("Relay Traffic", fmt.Sprintf("rx=%d B  tx=%d B", rep.TotalRelayRx, rep.TotalRelayTx))
	}
	for _, warn := range rep.Warnings {
		p.Warn("%s", warn)
	}
	if rep.Verified {
		p.OK("SQLite integrity_check, foreign_key_check, counts, traffic sums & Argon2id/TOTP verified")
	}
}

func migrateEnvOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
