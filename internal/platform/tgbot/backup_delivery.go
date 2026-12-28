// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/backup"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

// System settings keys controlling scheduled and manual Telegram backups.
const (
	SettingBackupSchedule   = "telegram_backup_schedule"   // off | daily | weekly
	SettingBackupPassphrase = "telegram_backup_passphrase" // optional AES-256-GCM sealed passphrase
	SettingBackupLastAt     = "telegram_backup_last_at"    // RFC3339 timestamp
)

const backupTickInterval = 30 * time.Minute

// WithBackupDirs configures Control Plane data/backup directories for Telegram backup delivery.
func WithBackupDirs(dataDir, backupDir string) Option {
	return func(m *Manager) {
		m.dataDir = strings.TrimSpace(dataDir)
		m.backupDir = strings.TrimSpace(backupDir)
	}
}

func (m *Manager) runBackupLoop(ctx context.Context) {
	ticker := time.NewTicker(backupTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.CheckScheduledBackup(ctx, now.UTC())
		}
	}
}

// CheckScheduledBackup exports and sends a scheduled backup to all admin chats when due.
func (m *Manager) CheckScheduledBackup(ctx context.Context, now time.Time) bool {
	b, cfg := m.getActive()
	if b == nil || m.dataDir == "" {
		return false
	}
	interval := backupScheduleInterval(cfg.BackupSchedule)
	if interval <= 0 {
		return false
	}
	if lastStr, err := getSettingValue(ctx, m.store, SettingBackupLastAt); err == nil && lastStr != "" {
		if last, pErr := time.Parse(time.RFC3339, lastStr); pErr == nil && now.Sub(last) < interval {
			return false
		}
	}
	if cfg.BackupPassphraseErr != nil {
		m.logWarn("scheduled telegram backup aborted: failed to decrypt backup passphrase", logger.KeyError, cfg.BackupPassphraseErr)
		return false
	}
	res, err := m.exportBackupBundle(ctx, cfg.BackupPassphrase)
	if err != nil {
		m.logWarn("scheduled telegram backup failed", logger.KeyError, err)
		return false
	}
	admins := m.collectAdminChatIDs(ctx, &cfg)
	if len(admins) == 0 {
		return false
	}
	delivered := false
	for _, chatID := range admins {
		lang := m.langForTelegramID(ctx, chatID)
		if m.deliverBackupDocument(ctx, b, chatID, lang, res, true) {
			delivered = true
		}
	}
	// Record last_at ONLY after at least one admin actually received the backup (M-33).
	if delivered {
		_ = m.store.UpsertSetting(ctx, &domain.SystemSetting{
			Key:   SettingBackupLastAt,
			Value: now.UTC().Format(time.RFC3339),
		})
	}
	return delivered
}

func (m *Manager) sendManualBackupToChat(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User) {
	if m.dataDir == "" {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "backup_no_dir"), nil)
		return
	}
	_, cfg := m.getActive()
	if cfg.BackupPassphraseErr != nil {
		m.sendHTML(ctx, b, chatID, "❌ Backup passphrase cannot be decrypted (refusing plaintext export)", nil)
		return
	}
	res, err := m.exportBackupBundle(ctx, cfg.BackupPassphrase)
	if err != nil {
		m.sendHTML(ctx, b, chatID, "❌ "+esc(err.Error()), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  admin.ID,
		Contour:  contourBot,
		Action:   "export_backup_telegram",
		TargetID: res.Filename,
	})
	m.deliverBackupDocument(ctx, b, chatID, admin.Language, res, false)
}

func (m *Manager) exportBackupBundle(ctx context.Context, passphrase string) (*backup.ExportResult, error) {
	nodes, _ := m.store.ListNodes(ctx)
	peers, _, _ := m.store.ListPeers(ctx, &store.PeerFilter{Limit: 1000})
	users, _, _ := m.store.ListUsers(ctx, "", 1000, 0)
	return backup.Export(ctx, &backup.ExportInput{
		DataDir:      m.dataDir,
		BackupDir:    m.backupDir,
		NeziaVersion: buildinfo.Version,
		Passphrase:   strings.TrimSpace(passphrase),
		NodesCount:   len(nodes),
		PeersCount:   len(peers),
		UsersCount:   len(users),
		SnapshotDB:   m.store.Backup,
	})
}

func (m *Manager) deliverBackupDocument(ctx context.Context, b *bot.Bot, chatID int64, lang string, res *backup.ExportResult, scheduled bool) bool {
	encLabel := "plain tar.gz"
	if res.Manifest != nil && res.Manifest.Encrypted {
		encLabel = "AES-256-GCM encrypted"
	}
	prefix := "💾 Nezia Backup"
	if scheduled {
		prefix = "🗓 Scheduled Nezia Backup"
	}
	if normalizeLang(lang) == langRU {
		prefix = "💾 Бэкап Nezia"
		if scheduled {
			prefix = "🗓 Плановый бэкап Nezia"
		}
		if res.Manifest != nil && res.Manifest.Encrypted {
			encLabel = "зашифрован AES-256-GCM"
		} else {
			encLabel = "без пароля (.tar.gz)"
		}
	}
	caption := fmt.Sprintf("%s (%s · %s)\nNodes: %d · Peers: %d · Users: %d",
		prefix, encLabel, formatBytes(int64(len(res.Bytes))),
		res.Manifest.NodesCount, res.Manifest.PeersCount, res.Manifest.UsersCount,
	)
	_, err := b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   chatID,
		Document: &models.InputFileUpload{Filename: res.Filename, Data: bytes.NewReader(res.Bytes)},
		Caption:  caption,
	})
	if err != nil {
		_, cfg := m.getActive()
		m.logWarn("telegram backup upload failed", "chat_id", chatID, logger.KeyError, RedactToken(err.Error(), cfg.Token))
		return false
	}
	return true
}

func backupScheduleInterval(raw string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "daily":
		return 24 * time.Hour
	case "weekly":
		return 7 * 24 * time.Hour
	default:
		return 0
	}
}
