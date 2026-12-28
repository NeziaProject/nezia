// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package sqlite implements store.Store on pure-Go modernc.org/sqlite with
// split read/write WAL pools and BEGIN IMMEDIATE transactional integrity (ADR-0011).
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go CGO-free SQLite driver

	"github.com/NeziaProject/nezia/internal/core/store"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var _ store.Store = (*DB)(nil)

// DB wraps split read/write SQLite pools configured for WAL concurrency.
type DB struct {
	writer *sql.DB
	reader *sql.DB
	path   string
}

// Open opens or initializes the SQLite database at path and applies embedded migrations.
// Use ":memory:" for hermetic in-memory tests (single shared pool).
func Open(ctx context.Context, path string) (*DB, error) {
	isMemory := path == ":memory:"
	if !isMemory {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, fmt.Errorf("create sqlite dir: %w", err)
		}
	}

	writerDSN := buildDSN(path, false)
	writer, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err = applyPragmas(ctx, writer, isMemory); err != nil {
		_ = writer.Close()
		return nil, err
	}

	reader := writer
	if !isMemory {
		reader, err = sql.Open("sqlite", buildDSN(path, true))
		if err != nil {
			_ = writer.Close()
			return nil, fmt.Errorf("open sqlite reader: %w", err)
		}
		reader.SetMaxOpenConns(4)
		reader.SetMaxIdleConns(4)
		if err = applyPragmas(ctx, reader, false); err != nil {
			_ = reader.Close()
			_ = writer.Close()
			return nil, err
		}
	}

	db := &DB{writer: writer, reader: reader, path: path}
	if err := db.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// Close closes both read and write pools cleanly.
func (d *DB) Close() error {
	var errs []error
	if d.reader != nil && d.reader != d.writer {
		errs = append(errs, d.reader.Close())
	}
	if d.writer != nil {
		errs = append(errs, d.writer.Close())
	}
	return errors.Join(errs...)
}

// Backup writes a hot, transactionally consistent snapshot using SQLite VACUUM INTO.
func (d *DB) Backup(ctx context.Context, destPath string) error {
	clean := filepath.Clean(destPath)
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	_ = os.Remove(clean)
	if _, err := d.writer.ExecContext(ctx, "VACUUM INTO ?", clean); err != nil {
		return fmt.Errorf("sqlite vacuum into %s: %w", clean, err)
	}
	return nil
}

// withWriteTx executes fn inside a BEGIN IMMEDIATE transaction on the single-writer pool.
func (d *DB) withWriteTx(ctx context.Context, fn func(conn *sql.Conn) error) error {
	conn, err := d.writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire sqlite write conn: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin immediate: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit immediate: %w", err)
	}
	committed = true
	return nil
}

func (d *DB) migrate(ctx context.Context) error {
	const createTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	);`
	if _, err := d.writer.ExecContext(ctx, createTable); err != nil {
		return fmt.Errorf("init schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var exists int
		err := d.writer.QueryRowContext(ctx, "SELECT COUNT(1) FROM schema_migrations WHERE version = ?", name).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if exists > 0 {
			continue
		}
		raw, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		if err := d.withWriteTx(ctx, func(conn *sql.Conn) error {
			if _, execErr := conn.ExecContext(ctx, string(raw)); execErr != nil {
				return fmt.Errorf("apply migration %s: %w", name, execErr)
			}
			_, insErr := conn.ExecContext(ctx,
				"INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)",
				name, formatTime(time.Now().UTC()),
			)
			return insErr
		}); err != nil {
			return err
		}
	}
	return nil
}

func buildDSN(path string, readOnly bool) string {
	if path == ":memory:" {
		return ":memory:"
	}
	params := "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-16000)"
	if readOnly {
		return "file:" + path + "?mode=ro&" + params
	}
	return "file:" + path + "?_pragma=journal_mode(WAL)&" + params
}

func applyPragmas(ctx context.Context, db *sql.DB, isMemory bool) error {
	stmts := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	if !isMemory {
		stmts = append([]string{"PRAGMA journal_mode = WAL;"}, stmts...)
	}
	for _, q := range stmts {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("sqlite pragma %q: %w", q, err)
		}
	}
	return nil
}
