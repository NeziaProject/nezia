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
	"sort"
	"strings"
	"time"
)

const (
	// FormatVersion identifies the Nezia portable backup manifest schema.
	FormatVersion = 1
	// DefaultKeepCount controls how many local bundles are retained on disk.
	DefaultKeepCount = 10
	maxBundleBytes   = 256 << 20 // 256 MiB safety cap
)

// SnapshotFunc produces a consistent online SQLite backup at destPath (VACUUM INTO).
type SnapshotFunc func(ctx context.Context, destPath string) error

// Manifest describes every file inside a portable Nezia backup bundle.
type Manifest struct {
	FormatVersion int               `json:"format_version"`
	CreatedAt     time.Time         `json:"created_at"`
	NeziaVersion  string            `json:"nezia_version"`
	Encrypted     bool              `json:"encrypted"`
	Files         map[string]string `json:"files"` // relative path -> lowercase sha256
	NodesCount    int               `json:"nodes_count,omitempty"`
	PeersCount    int               `json:"peers_count,omitempty"`
	UsersCount    int               `json:"users_count,omitempty"`
}

// ExportInput configures a full Control Plane bundle export.
type ExportInput struct {
	DataDir      string
	BackupDir    string // Optional: if set, saves a rotated copy on disk
	NeziaVersion string
	Passphrase   string // Optional: encrypts bundle with Argon2id + AES-256-GCM
	KeepCount    int
	NodesCount   int
	PeersCount   int
	UsersCount   int
	SnapshotDB   SnapshotFunc
}

// ExportResult holds the finished bundle bytes, filename, and manifest.
type ExportResult struct {
	Filename  string
	SavedPath string
	Bytes     []byte
	Manifest  *Manifest
}

// Export builds a verified tar.gz (or encrypted .enc) full backup bundle.
func Export(ctx context.Context, in *ExportInput) (*ExportResult, error) {
	if in == nil || strings.TrimSpace(in.DataDir) == "" {
		return nil, errors.New("data_dir is required")
	}
	tmpDir, err := os.MkdirTemp("", "nezia-backup-export-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dbPath := filepath.Join(tmpDir, "nezia.db")
	if in.SnapshotDB != nil {
		if snapErr := in.SnapshotDB(ctx, dbPath); snapErr != nil {
			return nil, fmt.Errorf("snapshot sqlite: %w", snapErr)
		}
	} else {
		raw, rErr := os.ReadFile(filepath.Join(in.DataDir, "nezia.db"))
		if rErr != nil {
			return nil, fmt.Errorf("read nezia.db: %w", rErr)
		}
		if wErr := os.WriteFile(dbPath, raw, 0o600); wErr != nil {
			return nil, wErr
		}
	}

	entries := make(map[string][]byte)
	dbBytes, err := os.ReadFile(dbPath)
	if err != nil {
		return nil, err
	}
	entries["nezia.db"] = dbBytes

	if mk, mkErr := os.ReadFile(filepath.Join(in.DataDir, "master.key")); mkErr == nil && len(mk) > 0 {
		entries["master.key"] = mk
	}
	pkiDir := filepath.Join(in.DataDir, "pki")
	if pkiItems, pErr := os.ReadDir(pkiDir); pErr == nil {
		for _, item := range pkiItems {
			if item.IsDir() {
				continue
			}
			name := item.Name()
			if raw, rErr := os.ReadFile(filepath.Join(pkiDir, name)); rErr == nil {
				entries["pki/"+name] = raw
			}
		}
	}

	now := time.Now().UTC()
	manifest := &Manifest{
		FormatVersion: FormatVersion,
		CreatedAt:     now,
		NeziaVersion:  in.NeziaVersion,
		Encrypted:     in.Passphrase != "",
		Files:         make(map[string]string, len(entries)),
		NodesCount:    in.NodesCount,
		PeersCount:    in.PeersCount,
		UsersCount:    in.UsersCount,
	}
	for rel, raw := range entries {
		sum := sha256.Sum256(raw)
		manifest.Files[rel] = hex.EncodeToString(sum[:])
	}

	tarGz, err := packTarGz(manifest, entries)
	if err != nil {
		return nil, err
	}

	ext := ".tar.gz"
	outBytes := tarGz
	if in.Passphrase != "" {
		enc, err := EncryptBundle(tarGz, in.Passphrase)
		if err != nil {
			return nil, err
		}
		outBytes = enc
		ext = ".nezia-backup.enc"
	}

	fname := fmt.Sprintf("nezia-backup-%s%s", now.Format("20060102-150405"), ext)
	res := &ExportResult{
		Filename: fname,
		Bytes:    outBytes,
		Manifest: manifest,
	}

	if in.BackupDir != "" {
		if err := os.MkdirAll(in.BackupDir, 0o750); err != nil {
			return nil, fmt.Errorf("mkdir backup dir: %w", err)
		}
		dest := filepath.Join(in.BackupDir, fname)
		if err := os.WriteFile(dest, outBytes, 0o600); err != nil {
			return nil, fmt.Errorf("save backup bundle: %w", err)
		}
		res.SavedPath = dest
		keep := in.KeepCount
		if keep <= 0 {
			keep = DefaultKeepCount
		}
		pruneOldBackups(in.BackupDir, keep)
	}
	return res, nil
}

func packTarGz(manifest *Manifest, entries map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	manBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeTarEntry(tw, "manifest.json", manBytes, 0o640); err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		mode := int64(0o640)
		if strings.HasSuffix(k, ".key") {
			mode = 0o600
		}
		if err := writeTarEntry(tw, k, entries[k], mode); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeTarEntry(tw *tar.Writer, name string, data []byte, mode int64) error {
	hdr := &tar.Header{
		Name:    name,
		Mode:    mode,
		Size:    int64(len(data)),
		ModTime: time.Now().UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := io.Copy(tw, bytes.NewReader(data))
	return err
}

func pruneOldBackups(dir string, keep int) {
	items, err := ListLocal(dir)
	if err != nil || len(items) <= keep {
		return
	}
	for _, old := range items[keep:] {
		if strings.HasPrefix(old.Name, "pre-restore-") {
			continue
		}
		_ = os.Remove(filepath.Join(dir, old.Name))
	}
}
