// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/platform/backup"
)

const (
	keyS3Enabled    = "s3_backup_enabled"
	keyS3Endpoint   = "s3_backup_endpoint"
	keyS3Region     = "s3_backup_region"
	keyS3Bucket     = "s3_backup_bucket"
	keyS3Prefix     = "s3_backup_prefix"
	keyS3AccessKey  = "s3_backup_access_key"
	keyS3SecretKey  = "s3_backup_secret_key"
	keyS3PathStyle  = "s3_backup_path_style"
	keyS3Schedule   = "s3_backup_schedule"
	keyS3KeepLast   = "s3_backup_keep_last"
	keyS3Passphrase = "s3_backup_passphrase"
	keyS3LastAt     = "s3_backup_last_at"
	keyS3LastKey    = "s3_backup_last_key"
	keyS3LastErr    = "s3_backup_last_error"
)

type s3SettingsView struct {
	Enabled       bool   `json:"enabled"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Bucket        string `json:"bucket"`
	Prefix        string `json:"prefix"`
	AccessKeyID   string `json:"access_key_id"`
	HasSecretKey  bool   `json:"has_secret_key"`
	PathStyle     bool   `json:"path_style"`
	Schedule      string `json:"schedule"`
	KeepLast      int    `json:"keep_last"`
	HasPassphrase bool   `json:"has_passphrase"`
	LastAt        string `json:"last_at,omitempty"`
	LastKey       string `json:"last_key,omitempty"`
	LastError     string `json:"last_error,omitempty"`
}

type s3SettingsUpdate struct {
	Enabled         *bool  `json:"enabled"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	PathStyle       *bool  `json:"path_style"`
	Schedule        string `json:"schedule"`
	KeepLast        int    `json:"keep_last"`
	Passphrase      string `json:"passphrase"`
	ClearPassphrase bool   `json:"clear_passphrase"`
}

func (s *Server) handleGetS3Backup(w http.ResponseWriter, r *http.Request) {
	cfg, view := s.loadS3Settings(r.Context())
	_ = cfg
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handlePutS3Backup(w http.ResponseWriter, r *http.Request) {
	var req s3SettingsUpdate
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid s3 backup payload")
		return
	}
	sched := strings.ToLower(strings.TrimSpace(req.Schedule))
	if sched == "" {
		sched = "off"
	}
	if sched != "off" && sched != "daily" && sched != "weekly" {
		writeError(w, http.StatusBadRequest, "schedule must be off, daily, or weekly")
		return
	}
	keep := req.KeepLast
	if keep < 0 {
		keep = 0
	}
	if keep > 365 {
		keep = 365
	}
	enabled := req.Enabled != nil && *req.Enabled
	pathStyle := req.PathStyle != nil && *req.PathStyle

	plain := map[string]string{
		keyS3Enabled:   strconv.FormatBool(enabled),
		keyS3Endpoint:  strings.TrimSpace(req.Endpoint),
		keyS3Region:    strings.TrimSpace(req.Region),
		keyS3Bucket:    strings.TrimSpace(req.Bucket),
		keyS3Prefix:    strings.TrimSpace(req.Prefix),
		keyS3AccessKey: strings.TrimSpace(req.AccessKeyID),
		keyS3PathStyle: strconv.FormatBool(pathStyle),
		keyS3Schedule:  sched,
		keyS3KeepLast:  strconv.Itoa(keep),
	}
	for k, v := range plain {
		if err := s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: k, Value: v}); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	if secret := strings.TrimSpace(req.SecretAccessKey); secret != "" && secret != "********" {
		if err := s.upsertSealedSetting(r.Context(), keyS3SecretKey, secret); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	if req.ClearPassphrase {
		_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: keyS3Passphrase, Value: "", Encrypted: true})
	} else if pass := strings.TrimSpace(req.Passphrase); pass != "" && pass != "********" {
		if err := s.upsertSealedSetting(r.Context(), keyS3Passphrase, pass); err != nil {
			writeDomainError(w, err)
			return
		}
	}

	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID,
		Contour: actorFrom(r.Context()).Contour,
		Action:  "update_s3_backup",
	})
	_, view := s.loadS3Settings(r.Context())
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleTestS3Backup(w http.ResponseWriter, r *http.Request) {
	saved, _ := s.loadS3Settings(r.Context())
	cfg := saved.clientCfg
	if r.ContentLength > 0 {
		var req s3SettingsUpdate
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid s3 test payload")
			return
		}
		if v := strings.TrimSpace(req.Endpoint); v != "" {
			cfg.Endpoint = v
		}
		if v := strings.TrimSpace(req.Region); v != "" {
			cfg.Region = v
		}
		if v := strings.TrimSpace(req.Bucket); v != "" {
			cfg.Bucket = v
		}
		if req.Prefix != "" {
			cfg.Prefix = strings.TrimSpace(req.Prefix)
		}
		if v := strings.TrimSpace(req.AccessKeyID); v != "" {
			cfg.AccessKeyID = v
		}
		if v := strings.TrimSpace(req.SecretAccessKey); v != "" && v != "********" {
			cfg.SecretAccessKey = v
		}
		if req.PathStyle != nil {
			cfg.PathStyle = *req.PathStyle
		}
	}
	cli, err := backup.NewS3Client(&cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := cli.TestConnection(r.Context()); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bucket": cfg.Bucket})
}

func (s *Server) handleUploadS3Backup(w http.ResponseWriter, r *http.Request) {
	res, err := s.executeS3BackupUpload(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Contour:  actorFrom(r.Context()).Contour,
		Action:   "upload_s3_backup",
		TargetID: res.Key,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) upsertSealedSetting(ctx context.Context, key, plaintext string) error {
	val := plaintext
	if s.sealer != nil && val != "" {
		sealed, err := s.sealer.Seal(val)
		if err != nil {
			return err
		}
		val = sealed
	}
	return s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: key, Value: val, Encrypted: true})
}
