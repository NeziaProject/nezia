// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (m *Manager) handleAdminUpdatesCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, data string) {
	switch data {
	case "adm:updates":
		m.showAdminUpdates(ctx, b, cb.chatID, cb.msgID, user)
	case "adm:cpota":
		m.triggerControlPlaneOTA(ctx, b, cb, user)
	case "adm:upgagents":
		m.upgradeAllOutdatedAgents(ctx, b, cb, user)
	}
}

func (m *Manager) showAdminUpdates(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	var sb strings.Builder
	sb.WriteString(tr(user.Language, "updates_title", esc(buildinfo.Version)))

	var sum *UpdatesSummary
	if m.updatesProvider != nil {
		if s, err := m.updatesProvider(ctx, false); err == nil && s != nil {
			sum = s
		}
	}
	if sum != nil && sum.LatestVersion != "" {
		sb.WriteString(tr(user.Language, "updates_latest", esc(sum.LatestVersion)))
		if !sum.UpdateAvailable {
			sb.WriteString(tr(user.Language, "updates_up_to_date"))
		}
	}
	if sum != nil && sum.UpgradePending != "" {
		sb.WriteString(tr(user.Language, "updates_cp_pending", esc(sum.UpgradePending)))
	}
	if sum != nil && sum.UpgradeError != "" {
		sb.WriteString(tr(user.Language, "updates_cp_err", esc(sum.UpgradeError)))
	}

	nodes, _ := m.store.ListNodes(ctx)
	outdated := 0
	for i := range nodes {
		n := &nodes[i]
		mark := "✅"
		if canQueueAgentUpgrade(n) {
			mark = "⬆️"
			outdated++
		}
		fmt.Fprintf(&sb, "\n%s <b>%s</b>: <code>%s</code>", mark, esc(n.Name), esc(n.AgentVersion))
	}

	var rows [][]models.InlineKeyboardButton
	if sum != nil && sum.UpdateAvailable && sum.CanOTA && m.cpUpgrade != nil && sum.UpgradePending == "" {
		rows = append(rows, []models.InlineKeyboardButton{
			btnPrimary(tr(user.Language, "btn_upgrade_cp")+" ("+sum.LatestVersion+")", "adm:cpota"),
		})
	}
	if outdated > 0 {
		rows = append(rows, []models.InlineKeyboardButton{
			btnSuccess(fmt.Sprintf("%s (%d)", tr(user.Language, "btn_upgrade_all_agents"), outdated), "adm:upgagents"),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)})
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), inlineKB(rows...))
}

func (m *Manager) triggerControlPlaneOTA(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User) {
	if m.cpUpgrade == nil {
		cb.toast(ctx, b, tr(user.Language, "updates_unavailable"), true)
		return
	}
	res, err := m.cpUpgrade(ctx, "", user.ID)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, "❌ "+esc(err.Error()), inlineKB(
			[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:updates")},
		))
		return
	}
	cb.toast(ctx, b, tr(user.Language, "toast_queued"), false)
	msg := tr(user.Language, "updates_cp_queued", esc(res.TargetVersion), esc(res.NodeName), res.Generation)
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, msg, inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:updates")},
	))
}

func (m *Manager) upgradeAllOutdatedAgents(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User) {
	target := strings.TrimSpace(buildinfo.Version)
	if target == "" || target == "dev" {
		cb.toast(ctx, b, tr(user.Language, "updates_unavailable"), true)
		return
	}
	nodes, _ := m.store.ListNodes(ctx)
	queued := 0
	for i := range nodes {
		n := &nodes[i]
		if !canQueueAgentUpgrade(n) {
			continue
		}
		_ = m.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.AgentUpgradeSettingKey(n.ID), Value: target})
		_ = m.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.AgentUpgradeErrSettingKey(n.ID), Value: ""})
		_, _ = m.store.BumpNodeGeneration(ctx, n.ID)
		queued++
	}
	if queued == 0 {
		cb.toast(ctx, b, tr(user.Language, "updates_agents_none"), false)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: user.ID, Contour: contourBot, Action: "upgrade_all_agents"})
	cb.toast(ctx, b, tr(user.Language, "toast_queued"), false)
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "updates_agents_queued", queued), inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:updates")},
	))
}

func (m *Manager) handleAdminBackupsCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, data string) {
	switch data {
	case "adm:backups":
		m.showAdminBackups(ctx, b, cb.chatID, cb.msgID, user)
	case "adm:backup", "adm:backup:tg":
		m.sendManualBackupToChat(ctx, b, cb.chatID, user)
		cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	case "adm:backup:s3":
		m.triggerS3BackupUpload(ctx, b, cb, user)
	}
}

func (m *Manager) showAdminBackups(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	_, cfg := m.getActive()
	tgSched := cfg.BackupSchedule
	if tgSched == "" {
		tgSched = "off"
	}
	s3State := "off"
	if en, _ := getSettingValue(ctx, m.store, "s3_backup_enabled"); strings.EqualFold(en, "true") {
		sched, _ := getSettingValue(ctx, m.store, "s3_backup_schedule")
		if sched == "" {
			sched = "manual"
		}
		s3State = "on (" + sched + ")"
	}
	rows := [][]models.InlineKeyboardButton{
		{btnPrimary(tr(user.Language, "btn_backup_tg"), "adm:backup:tg")},
	}
	if m.s3Upload != nil {
		rows = append(rows, []models.InlineKeyboardButton{
			btnSuccess(tr(user.Language, "btn_backup_s3"), "adm:backup:s3"),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "backups_title", esc(tgSched), esc(s3State)), inlineKB(rows...))
}

func (m *Manager) triggerS3BackupUpload(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User) {
	if m.s3Upload == nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "backup_s3_unavail"), inlineKB(
			[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:backups")},
		))
		return
	}
	res, err := m.s3Upload(ctx)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, "❌ "+esc(err.Error()), inlineKB(
			[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:backups")},
		))
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: user.ID, Contour: contourBot, Action: "upload_s3_backup", TargetID: res.Key,
	})
	cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	msg := tr(user.Language, "backup_s3_ok", esc(res.Key), formatBytes(int64(res.SizeBytes)), res.Pruned)
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, msg, inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:backups")},
	))
}
