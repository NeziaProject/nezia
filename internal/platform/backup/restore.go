// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Verify decrypts (if needed), validates manifest + SHA-256 of every file,
// and runs SQLite PRAGMA integrity_check without mutating any live state.
func Verify(ctx context.Context, blob []byte, passphrase string) (*Manifest, error) {
	man, _, err := unpackAndVerify(ctx, blob, passphrase)
	return man, err
}

// Restore verifies the bundle, snapshots current state as a pre-restore rollback
// file, and atomically replaces nezia.db, master.key, and pki/* in dataDir.
func Restore(ctx context.Context, dataDir, backupDir string, blob []byte, passphrase string) (*Manifest, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("data_dir is required")
	}
	man, files, err := unpackAndVerify(ctx, blob, passphrase)
	if err != nil {
		return nil, err
	}

	// Create automatic pre-restore safety snapshot if an existing DB is present.
	if _, statErr := os.Stat(filepath.Join(dataDir, "nezia.db")); statErr == nil && backupDir != "" {
		if safety, sErr := Export(ctx, &ExportInput{DataDir: dataDir, NeziaVersion: "pre-restore"}); sErr == nil {
			_ = os.MkdirAll(backupDir, 0o750)
			preName := fmt.Sprintf("pre-restore-%s.tar.gz", time.Now().UTC().Format("20060102-150405"))
			_ = os.WriteFile(filepath.Join(backupDir, preName), safety.Bytes, 0o600)
		}
	}

	if err := os.MkdirAll(filepath.Join(dataDir, "pki"), 0o700); err != nil {
		return nil, fmt.Errorf("mkdir pki: %w", err)
	}

	// Clear stale WAL/SHM sidecars before swapping nezia.db.
	_ = os.Remove(filepath.Join(dataDir, "nezia.db-wal"))
	_ = os.Remove(filepath.Join(dataDir, "nezia.db-shm"))

	for rel, raw := range files {
		dest, err := safeDestPath(dataDir, rel)
		if err != nil {
			return nil, err
		}
		mode := os.FileMode(0o640)
		if strings.HasSuffix(rel, ".key") {
			mode = 0o600
		}
		if err := atomicWriteFile(dest, raw, mode); err != nil {
			return nil, fmt.Errorf("restore %s: %w", rel, err)
		}
	}
	return man, nil
}

func unpackAndVerify(ctx context.Context, blob []byte, passphrase string) (*Manifest, map[string][]byte, error) {
	if len(blob) == 0 || int64(len(blob)) > maxBundleBytes {
		return nil, nil, errors.New("backup archive is empty or exceeds 256 MiB limit")
	}
	plain, err := DecryptBundle(blob, passphrase)
	if err != nil {
		return nil, nil, err
	}

	gz, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid backup gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var manBytes []byte
	var totalRead int64
	files := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read backup tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(hdr.Name))
		if strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") {
			return nil, nil, fmt.Errorf("unsafe archive entry: %s", hdr.Name)
		}
		remaining := maxBundleBytes - totalRead
		if remaining <= 0 {
			return nil, nil, errors.New("backup uncompressed payload exceeds 256 MiB limit")
		}
		raw, err := io.ReadAll(io.LimitReader(tr, remaining+1))
		if err != nil {
			return nil, nil, err
		}
		totalRead += int64(len(raw))
		if totalRead > maxBundleBytes {
			return nil, nil, errors.New("backup uncompressed payload exceeds 256 MiB limit")
		}
		if clean == "manifest.json" {
			manBytes = raw
		} else {
			if !isAllowedRestorePath(clean) {
				return nil, nil, fmt.Errorf("unexpected file path in backup archive: %s", clean)
			}
			files[clean] = raw
		}
	}
	if len(manBytes) == 0 {
		return nil, nil, errors.New("backup missing manifest.json")
	}
	var man Manifest
	if err := json.Unmarshal(manBytes, &man); err != nil {
		return nil, nil, fmt.Errorf("parse manifest.json: %w", err)
	}
	if man.FormatVersion != FormatVersion {
		return nil, nil, fmt.Errorf("unsupported backup format version %d", man.FormatVersion)
	}
	dbBytes, ok := files["nezia.db"]
	if !ok || len(dbBytes) == 0 {
		return nil, nil, errors.New("backup missing nezia.db")
	}
	// Reject unlisted archive files so unhashed payloads cannot bypass manifest verification (H-28).
	for rel := range files {
		if _, listed := man.Files[rel]; !listed {
			return nil, nil, fmt.Errorf("backup contains unlisted file not covered by manifest: %s", rel)
		}
	}
	for rel, expectedHash := range man.Files {
		if !isAllowedRestorePath(rel) {
			return nil, nil, fmt.Errorf("disallowed manifest path: %s", rel)
		}
		raw, exists := files[rel]
		if !exists {
			return nil, nil, fmt.Errorf("backup missing file listed in manifest: %s", rel)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != expectedHash {
			return nil, nil, fmt.Errorf("sha256 mismatch for %s", rel)
		}
	}
	if err := verifySQLiteIntegrity(ctx, dbBytes); err != nil {
		return nil, nil, err
	}
	return &man, files, nil
}

func isAllowedRestorePath(rel string) bool {
	if rel == "nezia.db" || rel == "master.key" {
		return true
	}
	if rest, ok := strings.CutPrefix(rel, "pki/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return strings.HasSuffix(rest, ".crt") || strings.HasSuffix(rest, ".key")
	}
	return false
}
