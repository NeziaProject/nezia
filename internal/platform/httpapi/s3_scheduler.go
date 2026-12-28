// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/backup"
)

const s3BackupTickInterval = 30 * time.Minute

type s3RuntimeSettings struct {
	enabled    bool
	schedule   string
	keepLast   int
	passphrase string
	lastAt     string
	clientCfg  backup.S3Config
}

type s3UploadResult struct {
	Key       string `json:"key"`
	Filename  string `json:"filename"`
	SizeBytes int    `json:"size_bytes"`
	Encrypted bool   `json:"encrypted"`
	Pruned    int    `json:"pruned"`
}

func (s *Server) loadS3Settings(ctx context.Context) (s3RuntimeSettings, s3SettingsView) {
	get := func(k string) string {
		st, err := s.store.GetSetting(ctx, k)
		if err != nil || st == nil {
			return ""
		}
		return strings.TrimSpace(st.Value)
	}
	getSealed := func(k string) string {
		st, err := s.store.GetSetting(ctx, k)
		if err != nil || st == nil || strings.TrimSpace(st.Value) == "" {
			return ""
		}
		if st.Encrypted && s.sealer != nil {
			plain, oErr := s.sealer.Open(st.Value)
			if oErr != nil {
				if s.log != nil {
					s.log.Warn("failed to decrypt sealed S3 setting", "key", k, "error", oErr)
				}
				return ""
			}
			return plain
		}
		return st.Value
	}

	enabled := strings.EqualFold(get(keyS3Enabled), "true")
	pathStyle := strings.EqualFold(get(keyS3PathStyle), "true")
	schedule := strings.ToLower(get(keyS3Schedule))
	if schedule == "" {
		schedule = "off"
	}
	keepRaw := get(keyS3KeepLast)
	keep := backup.DefaultKeepCount
	if keepRaw != "" {
		if parsed, err := strconv.Atoi(keepRaw); err == nil && parsed >= 0 {
			keep = parsed
		}
	}
	region := get(keyS3Region)
	if region == "" {
		region = "us-east-1"
	}
	secret := getSealed(keyS3SecretKey)
	pass := getSealed(keyS3Passphrase)
	lastAt := get(keyS3LastAt)
	lastKey := get(keyS3LastKey)
	lastErr := get(keyS3LastErr)

	rt := s3RuntimeSettings{
		enabled:    enabled,
		schedule:   schedule,
		keepLast:   keep,
		passphrase: pass,
		lastAt:     lastAt,
		clientCfg: backup.S3Config{
			Endpoint:        get(keyS3Endpoint),
			Region:          region,
			Bucket:          get(keyS3Bucket),
			Prefix:          get(keyS3Prefix),
			AccessKeyID:     get(keyS3AccessKey),
			SecretAccessKey: secret,
			PathStyle:       pathStyle,
		},
	}
	view := s3SettingsView{
		Enabled:       enabled,
		Endpoint:      rt.clientCfg.Endpoint,
		Region:        rt.clientCfg.Region,
		Bucket:        rt.clientCfg.Bucket,
		Prefix:        rt.clientCfg.Prefix,
		AccessKeyID:   rt.clientCfg.AccessKeyID,
		HasSecretKey:  secret != "",
		PathStyle:     pathStyle,
		Schedule:      schedule,
		KeepLast:      keep,
		HasPassphrase: pass != "",
		LastAt:        lastAt,
		LastKey:       lastKey,
		LastError:     lastErr,
	}
	return rt, view
}

func (s *Server) runS3BackupLoop(ctx context.Context) {
	ticker := time.NewTicker(s3BackupTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.checkScheduledS3Backup(ctx, now.UTC())
		}
	}
}

func (s *Server) checkScheduledS3Backup(ctx context.Context, now time.Time) bool {
	rt, _ := s.loadS3Settings(ctx)
	if !rt.enabled {
		return false
	}
	interval := s3ScheduleInterval(rt.schedule)
	if interval <= 0 {
		return false
	}
	if rt.lastAt != "" {
		if prev, err := time.Parse(time.RFC3339, rt.lastAt); err == nil && now.Sub(prev) < interval {
			return false
		}
	}
	_, err := s.executeS3BackupUpload(ctx, true)
	return err == nil
}

func (s *Server) executeS3BackupUpload(ctx context.Context, scheduled bool) (*s3UploadResult, error) {
	s.s3Mu.Lock()
	defer s.s3Mu.Unlock()

	rt, _ := s.loadS3Settings(ctx)
	cli, err := backup.NewS3Client(&rt.clientCfg)
	if err != nil {
		s.recordS3BackupError(ctx, err)
		return nil, err
	}

	nodes, _ := s.store.ListNodes(ctx)
	peers, _, _ := s.store.ListPeers(ctx, &store.PeerFilter{Limit: 1000})
	users, _, _ := s.store.ListUsers(ctx, "", 1000, 0)
	exp, err := backup.Export(ctx, &backup.ExportInput{
		DataDir:      s.resolveDataDir(),
		BackupDir:    s.cfg.BackupDir,
		NeziaVersion: buildinfo.Version,
		Passphrase:   rt.passphrase,
		NodesCount:   len(nodes),
		PeersCount:   len(peers),
		UsersCount:   len(users),
		SnapshotDB:   s.store.Backup,
	})
	if err != nil {
		s.recordS3BackupError(ctx, err)
		return nil, err
	}

	key, pruned, err := cli.UploadAndPrune(ctx, exp.Filename, exp.Bytes, rt.keepLast)
	if err != nil {
		s.recordS3BackupError(ctx, err)
		return nil, err
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: keyS3LastAt, Value: nowStr})
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: keyS3LastKey, Value: key})
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: keyS3LastErr, Value: ""})
	kind := "s3_backup_uploaded"
	if scheduled {
		kind = "s3_backup_scheduled"
	}
	_ = s.store.InsertFleetEvent(ctx, &domain.FleetEvent{
		Severity: severityInfo, Kind: kind,
		Message: fmt.Sprintf("S3 backup uploaded: s3://%s/%s (%d bytes, pruned=%d)", rt.clientCfg.Bucket, key, len(exp.Bytes), pruned),
	})
	return &s3UploadResult{
		Key:       key,
		Filename:  exp.Filename,
		SizeBytes: len(exp.Bytes),
		Encrypted: exp.Manifest != nil && exp.Manifest.Encrypted,
		Pruned:    pruned,
	}, nil
}

func (s *Server) recordS3BackupError(ctx context.Context, err error) {
	msg := strings.TrimSpace(err.Error())
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: keyS3LastErr, Value: msg})
	_ = s.store.InsertFleetEvent(ctx, &domain.FleetEvent{
		Severity: "warn", Kind: "s3_backup_error",
		Message: "S3 backup failed: " + msg,
	})
	if s.bus != nil {
		s.bus.Publish(&plugins.Event{
			Type:     "backup.s3_failed",
			Severity: "warn",
			Message:  "S3 backup failed: " + msg,
		})
	}
}

func s3ScheduleInterval(raw string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "daily":
		return 24 * time.Hour
	case "weekly":
		return 7 * 24 * time.Hour
	default:
		return 0
	}
}
