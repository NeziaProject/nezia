// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver for PRAGMA integrity_check
)

// FileInfo describes a backup bundle stored in BackupDir.
type FileInfo struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	Encrypted bool      `json:"encrypted"`
	CreatedAt time.Time `json:"created_at"`
}

// ListLocal lists backup files stored in backupDir, newest first.
func ListLocal(backupDir string) ([]FileInfo, error) {
	if strings.TrimSpace(backupDir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]FileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isBackupFilename(name) {
			continue
		}
		info, iErr := e.Info()
		if iErr != nil {
			continue
		}
		out = append(out, FileInfo{
			Name:      name,
			SizeBytes: info.Size(),
			Encrypted: strings.HasSuffix(name, ".enc"),
			CreatedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// SafeLocalPath resolves a backup filename inside backupDir, blocking traversal.
func SafeLocalPath(backupDir, name string) (string, error) {
	clean := filepath.Base(strings.TrimSpace(name))
	if clean == "" || clean != name || !isBackupFilename(clean) {
		return "", errors.New("invalid backup filename")
	}
	return filepath.Join(backupDir, clean), nil
}

func verifySQLiteIntegrity(ctx context.Context, dbBytes []byte) error {
	tmp, err := os.CreateTemp("", "nezia-verify-*.db")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, wErr := tmp.Write(dbBytes); wErr != nil {
		_ = tmp.Close()
		return wErr
	}
	_ = tmp.Close()

	db, err := sql.Open("sqlite", tmpPath+"?_pragma=query_only(1)")
	if err != nil {
		return fmt.Errorf("open sqlite for integrity check: %w", err)
	}
	defer func() { _ = db.Close() }()

	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&res); err != nil {
		return fmt.Errorf("sqlite integrity_check failed: %w", err)
	}
	if strings.ToLower(strings.TrimSpace(res)) != "ok" {
		return fmt.Errorf("sqlite integrity_check returned %q", res)
	}
	return nil
}

func safeDestPath(dataDir, rel string) (string, error) {
	if rel == "nezia.db" || rel == "master.key" {
		return filepath.Join(dataDir, rel), nil
	}
	if strings.HasPrefix(rel, "pki/") {
		base := filepath.Base(rel)
		if "pki/"+base == rel && base != "." && base != ".." {
			return filepath.Join(dataDir, "pki", base), nil
		}
	}
	return "", fmt.Errorf("disallowed restore target: %s", rel)
}

func atomicWriteFile(dest string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".nezia-restore-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmp.Chmod(mode)
	_ = tmp.Close()
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func isBackupFilename(name string) bool {
	return strings.HasSuffix(name, ".tar.gz") ||
		strings.HasSuffix(name, ".nezia-backup.enc") ||
		strings.HasSuffix(name, ".db")
}
