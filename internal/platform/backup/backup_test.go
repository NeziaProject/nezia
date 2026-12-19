// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package backup_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/NeziaProject/nezia/internal/platform/backup"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestExportVerifyAndRestoreEncryptedBundle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	srcDir := t.TempDir()
	backupDir := filepath.Join(srcDir, "backups")
	db, err := sqlite.Open(ctx, filepath.Join(srcDir, "nezia.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	if wErr := os.WriteFile(filepath.Join(srcDir, "master.key"), []byte("super-secret-master-key-32bytes!"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if mkErr := os.MkdirAll(filepath.Join(srcDir, "pki"), 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	if caErr := os.WriteFile(filepath.Join(srcDir, "pki", "ca.crt"), []byte("CA-CERT-DATA"), 0o644); caErr != nil {
		t.Fatal(caErr)
	}

	exp, err := backup.Export(ctx, &backup.ExportInput{
		DataDir:      srcDir,
		BackupDir:    backupDir,
		NeziaVersion: "1.1.0",
		Passphrase:   "strong-backup-pass",
		NodesCount:   3,
		PeersCount:   18,
		UsersCount:   3,
		SnapshotDB:   db.Backup,
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !backup.IsEncrypted(exp.Bytes) {
		t.Fatal("expected encrypted NZBK1 bundle")
	}
	if _, vErr := backup.Verify(ctx, exp.Bytes, ""); !errors.Is(vErr, backup.ErrPassphraseRequired) {
		t.Fatalf("expected ErrPassphraseRequired, got %v", vErr)
	}
	if _, vErr := backup.Verify(ctx, exp.Bytes, "wrong-pass"); !errors.Is(vErr, backup.ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed, got %v", vErr)
	}

	man, err := backup.Verify(ctx, exp.Bytes, "strong-backup-pass")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if man.NodesCount != 3 || man.PeersCount != 18 || man.Files["master.key"] == "" || man.Files["pki/ca.crt"] == "" {
		t.Fatalf("unexpected manifest: %+v", man)
	}

	dstDir := t.TempDir()
	dstBackups := filepath.Join(dstDir, "backups")
	if _, rErr := backup.Restore(ctx, dstDir, dstBackups, exp.Bytes, "strong-backup-pass"); rErr != nil {
		t.Fatalf("Restore: %v", rErr)
	}
	gotKey, err := os.ReadFile(filepath.Join(dstDir, "master.key"))
	if err != nil || string(gotKey) != "super-secret-master-key-32bytes!" {
		t.Fatalf("restored master.key mismatch: %q err=%v", string(gotKey), err)
	}
	gotCA, err := os.ReadFile(filepath.Join(dstDir, "pki", "ca.crt"))
	if err != nil || string(gotCA) != "CA-CERT-DATA" {
		t.Fatalf("restored ca.crt mismatch: %q err=%v", string(gotCA), err)
	}

	list, err := backup.ListLocal(backupDir)
	if err != nil || len(list) != 1 || !list[0].Encrypted {
		t.Fatalf("ListLocal unexpected: %+v err=%v", list, err)
	}
}
