// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

var sensitiveSettingKeys = map[string]bool{
	"telegram_bot_token":         true,
	"telegram_backup_passphrase": true,
	"s3_backup_secret_key":       true,
	"s3_backup_passphrase":       true,
	"plugin_secret":              true,
}

// allowedOperatorSettingKeys strictly scopes GET/PUT /api/v1/settings so internal control-plane
// keys (uplinks_policy:*, rebind_cp:*, awg_setup:*, ssh_harden:*, cp_ota_node_id, etc.) are never
// exposed or mutated via the generic settings endpoint (C-01).
var allowedOperatorSettingKeys = map[string]bool{
	"telegram_bot_enabled":        true,
	"telegram_bot_token":          true,
	"telegram_bot_admin_ids":      true,
	"telegram_bot_alerts_enabled": true,
	"telegram_bot_default_lang":   true,
	"telegram_backup_schedule":    true,
	"telegram_backup_passphrase":  true,
	"public_base_url":             true,
	"update_check_enabled":        true,
	"economy_enabled":             true,
	"plugin_secret":               true,
}

func (s *Server) handleAnalyticsHistory(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 90 {
		days = 30
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	snaps, err := s.store.ListTrafficSnapshots(r.Context(), r.URL.Query().Get("node_id"), since)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snaps})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := s.store.ListFleetEvents(r.Context(), r.URL.Query().Get("node_id"), limit)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	logs, total, err := s.store.ListAuditLogs(r.Context(), q.Get("action"), limit, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs, "total": total})
}

func (s *Server) handleListSettings(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListSettings(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make(map[string]string, len(items))
	for _, it := range items {
		if !allowedOperatorSettingKeys[it.Key] {
			continue
		}
		if it.Encrypted {
			if it.Value != "" {
				out[it.Key] = "********"
			}
			continue
		}
		out[it.Key] = it.Value
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": out})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings map")
		return
	}
	for k := range req {
		if !allowedOperatorSettingKeys[k] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("setting key %q is not editable via /api/v1/settings", k))
			return
		}
	}
	botTouched := false
	for k, v := range req {
		if strings.HasPrefix(k, "telegram_bot_") || strings.HasPrefix(k, "telegram_backup_") || k == "public_base_url" {
			botTouched = true
		}
		enc := sensitiveSettingKeys[k]
		val := v
		if enc {
			if val == "********" {
				continue
			}
			if val != "" && s.sealer != nil {
				sealed, err := s.sealer.Seal(val)
				if err != nil {
					writeDomainError(w, err)
					return
				}
				val = sealed
			}
		}
		if err := s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: k, Value: val, Encrypted: enc}); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	if botTouched && s.onBotCfg != nil {
		reloadCtx := context.WithoutCancel(r.Context())
		go s.onBotCfg(reloadCtx)
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "update_settings"})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotStatus(w http.ResponseWriter, _ *http.Request) {
	if s.botStatus == nil {
		writeJSON(w, http.StatusOK, BotStatus{})
		return
	}
	writeJSON(w, http.StatusOK, s.botStatus())
}

func (s *Server) handleBackupNow(w http.ResponseWriter, r *http.Request) {
	fname := fmt.Sprintf("nezia-%s.db", time.Now().UTC().Format("20060102-150405"))
	dest := filepath.Join(s.cfg.BackupDir, fname)
	if err := s.store.Backup(r.Context(), dest); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "backup_now", TargetID: fname})
	writeJSON(w, http.StatusOK, map[string]string{"backup": fname})
}
