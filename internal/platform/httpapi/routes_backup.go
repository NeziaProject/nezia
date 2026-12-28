// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/backup"
)

const maxUploadBackupBytes = 128 << 20 // 128 MiB upload cap for WebUI restore

// SetRestartHook registers a graceful restart trigger invoked after WebUI restore.
func (s *Server) SetRestartHook(fn func()) {
	s.onRestart = fn
}

func (s *Server) resolveDataDir() string {
	if strings.TrimSpace(s.cfg.DataDir) != "" {
		return s.cfg.DataDir
	}
	if strings.TrimSpace(s.cfg.BackupDir) != "" {
		return filepath.Dir(s.cfg.BackupDir)
	}
	return "/var/lib/nezia"
}

func (s *Server) handleListBackups(w http.ResponseWriter, _ *http.Request) {
	items, err := backup.ListLocal(s.cfg.BackupDir)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if items == nil {
		items = []backup.FileInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": items})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	p, err := backup.SafeLocalPath(s.cfg.BackupDir, r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		writeError(w, http.StatusNotFound, "backup file not found")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(p)))
	_, _ = w.Write(raw)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	p, err := backup.SafeLocalPath(s.cfg.BackupDir, r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.Remove(p); err != nil {
		writeError(w, http.StatusNotFound, "backup file not found")
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "delete_backup",
		TargetID: filepath.Base(p),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	// Fail-closed: never silently export an unencrypted backup when the caller sent malformed JSON (H-26).
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid backup export payload")
		return
	}

	nodes, _ := s.store.ListNodes(r.Context())
	peers, _, _ := s.store.ListPeers(r.Context(), &store.PeerFilter{Limit: -1})
	users, _, _ := s.store.ListUsers(r.Context(), "", 1000, 0)

	res, err := backup.Export(r.Context(), &backup.ExportInput{
		DataDir:      s.resolveDataDir(),
		BackupDir:    s.cfg.BackupDir,
		NeziaVersion: buildinfo.Version,
		Passphrase:   req.Passphrase,
		NodesCount:   len(nodes),
		PeersCount:   len(peers),
		UsersCount:   len(users),
		SnapshotDB:   s.store.Backup,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Action:   "export_backup",
		TargetID: res.Filename,
	})
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Filename))
	w.Header().Set("X-Nezia-Backup-Filename", res.Filename)
	_, _ = w.Write(res.Bytes)
}

func readUploadedBundle(r *http.Request) (raw []byte, passphrase string, err error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxUploadBackupBytes)
	if err = r.ParseMultipartForm(32 << 20); err != nil {
		return nil, "", fmt.Errorf("parse multipart upload: %w", err)
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	f, _, fErr := r.FormFile("file")
	if fErr != nil {
		return nil, "", fmt.Errorf("missing backup file field: %w", fErr)
	}
	defer func() { _ = f.Close() }()
	raw, err = io.ReadAll(io.LimitReader(f, maxUploadBackupBytes))
	if err != nil {
		return nil, "", err
	}
	return raw, r.FormValue("passphrase"), nil
}

func (s *Server) handleVerifyBackup(w http.ResponseWriter, r *http.Request) {
	raw, pass, err := readUploadedBundle(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	man, err := backup.Verify(r.Context(), raw, pass)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "manifest": man})
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	raw, pass, err := readUploadedBundle(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	man, err := backup.Restore(r.Context(), s.resolveDataDir(), s.cfg.BackupDir, raw, pass)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"restored":   true,
		"restarting": s.onRestart != nil,
		"manifest":   man,
	})
	if s.onRestart != nil {
		go func() {
			time.Sleep(600 * time.Millisecond)
			s.onRestart()
		}()
	}
}
