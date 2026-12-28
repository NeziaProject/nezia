// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/plugins"
)

const alertCooldown = 30 * time.Second

func (m *Manager) consumeAlertEvents(ctx context.Context, ch <-chan plugins.Event) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			m.dispatchBusEvent(ctx, &ev)
		}
	}
}

func (m *Manager) dispatchBusEvent(ctx context.Context, ev *plugins.Event) {
	b, cfg := m.getActive()
	if b == nil {
		return
	}

	switch ev.Type {
	case "node.offline", "node.online", "node.reconcile_error", "node.reconcile_recovered", "node.audit_warn",
		"uplink.failover", "uplink.recovered", "smartentry.sync_failed":
		m.notifyAdminFleetAlert(ctx, b, &cfg, ev)
	case "backup.s3_failed":
		if !cfg.AlertsEnabled || !m.allowAlert("backup.s3_failed") {
			return
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			kb := inlineKB([]models.InlineKeyboardButton{
				btnPrimary(tr(lang, "btn_backup_s3"), "adm:backup:s3"),
			})
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_s3_failed", esc(ev.Message)), kb)
		}
	case "cp.upgraded":
		if !cfg.AlertsEnabled || !m.allowAlert("cp.upgraded") {
			return
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_cp_upgraded", esc(ev.Message)), inlineKB(
				[]models.InlineKeyboardButton{btnDefault(tr(lang, "btn_admin_updates"), "adm:updates")},
			))
		}
	case "agent.upgraded":
		if !cfg.AlertsEnabled || !m.allowAlert("agent.upgraded:"+ev.NodeID) {
			return
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			row := make([]models.InlineKeyboardButton, 0, 2)
			if ev.NodeID != "" {
				row = append(row, btnDefault(tr(lang, "btn_open_node"), "adm:node:view:"+ev.NodeID))
			}
			row = append(row, btnDefault(tr(lang, "btn_admin_updates"), "adm:updates"))
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_agent_upgraded", esc(ev.Message)), inlineKB(row))
		}
	case "agent.upgrade_failed":
		if !cfg.AlertsEnabled || !m.allowAlert("agent.upgrade_failed:"+ev.NodeID) {
			return
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_agent_upgrade_failed", esc(ev.Message)), inlineKB(
				[]models.InlineKeyboardButton{btnDefault(tr(lang, "btn_admin_updates"), "adm:updates")},
			))
		}
	case "update.available":
		m.notifyAdminUpdateAvailable(ctx, b, &cfg, ev)
	case "request.created":
		m.notifyAdminRequestCreated(ctx, b, &cfg, ev)
	case "ticket.created", "ticket.user_reply":
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			kb := inlineKB([]models.InlineKeyboardButton{
				btnPrimary("💬 #"+shortID(ev.TargetID), "tk:view:"+ev.TargetID),
			})
			msg := fmt.Sprintf("💬 <b>Ticket #%s</b>\n%s", shortID(ev.TargetID), esc(ev.Message))
			m.sendHTML(ctx, b, chatID, msg, kb)
		}
	case "ticket.replied":
		m.notifyTicketReplyToUser(ctx, b, ev.TargetID, ev.Message)
	case "request.updated":
		if vr, err := m.store.GetRequestByID(ctx, ev.TargetID); err == nil {
			m.notifyRequestDecision(ctx, b, vr)
		}
	case "invite.redeemed":
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			kb := inlineKB([]models.InlineKeyboardButton{
				btnDefault(tr(lang, "btn_open_peer"), "adm:peer:"+ev.TargetID),
			})
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_invite_redeemed", esc(ev.Message)), kb)
		}
	}
}

func (m *Manager) notifyAdminFleetAlert(ctx context.Context, b *bot.Bot, cfg *RuntimeConfig, ev *plugins.Event) {
	if !cfg.AlertsEnabled || !m.allowAlert(ev.Type+":"+ev.NodeID) {
		return
	}
	icon := "ℹ️"
	switch {
	case ev.Type == "node.offline" || ev.Type == "node.reconcile_error" || ev.Severity == "crit":
		icon = "🔴"
	case ev.Type == "node.online" || ev.Type == "node.reconcile_recovered" || ev.Type == "uplink.recovered":
		icon = "🟢"
	case ev.Type == "uplink.failover" || ev.Type == "smartentry.sync_failed" || ev.Severity == "warn":
		icon = "⚠️"
	}
	for _, chatID := range m.collectAdminChatIDs(ctx, cfg) {
		lang := m.langForTelegramID(ctx, chatID)
		m.sendHTML(ctx, b, chatID, tr(lang, "alert_fleet", icon, esc(ev.Message)), nil)
	}
}

func (m *Manager) notifyAdminUpdateAvailable(ctx context.Context, b *bot.Bot, cfg *RuntimeConfig, ev *plugins.Event) {
	if !cfg.AlertsEnabled || !m.allowAlert("update.available") {
		return
	}
	for _, chatID := range m.collectAdminChatIDs(ctx, cfg) {
		lang := m.langForTelegramID(ctx, chatID)
		var rows [][]models.InlineKeyboardButton
		if m.cpUpgrade != nil {
			rows = append(rows, []models.InlineKeyboardButton{
				btnPrimary(tr(lang, "btn_upgrade_cp"), "adm:cpota"),
			})
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(tr(lang, "btn_admin_updates"), "adm:updates"),
		})
		m.sendHTML(ctx, b, chatID, tr(lang, "alert_update", esc(ev.Message)), inlineKB(rows...))
	}
}

func (m *Manager) notifyAdminRequestCreated(ctx context.Context, b *bot.Bot, cfg *RuntimeConfig, ev *plugins.Event) {
	vr, err := m.store.GetRequestByID(ctx, ev.TargetID)
	if err != nil {
		return
	}
	who := shortID(vr.UserID)
	if u, uErr := m.store.GetUserByID(ctx, vr.UserID); uErr == nil {
		who = formatUserHandle(u)
	}
	now := time.Now().UTC()
	for _, chatID := range m.collectAdminChatIDs(ctx, cfg) {
		lang := m.langForTelegramID(ctx, chatID)
		created := formatRelativeTime(lang, &vr.CreatedAt, now)
		kb := inlineKB([]models.InlineKeyboardButton{
			btnSuccess(tr(lang, "btn_approve"), "req:approve:"+vr.ID),
			btnDanger(tr(lang, "btn_reject"), "req:reject:"+vr.ID),
		})
		m.sendHTML(ctx, b, chatID, tr(lang, "req_card_admin", who, esc(vr.Label), string(vr.DeviceType), esc(created)), kb)
	}
}

func (m *Manager) allowAlert(key string) bool {
	m.alertMu.Lock()
	defer m.alertMu.Unlock()
	now := time.Now().UTC()
	if prev, ok := m.lastAlert[key]; ok && now.Sub(prev) < alertCooldown {
		return false
	}
	m.lastAlert[key] = now
	return true
}

func (m *Manager) collectAdminChatIDs(ctx context.Context, cfg *RuntimeConfig) []int64 {
	seen := make(map[int64]bool, len(cfg.AdminIDs))
	out := make([]int64, 0, len(cfg.AdminIDs))
	for id := range cfg.AdminIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for offset := 0; ; offset += 200 {
		users, total, err := m.store.ListUsers(ctx, "", 200, offset)
		if err != nil || len(users) == 0 {
			break
		}
		for i := range users {
			u := &users[i]
			if u.IsAdmin && u.TelegramID != nil && *u.TelegramID > 0 && !seen[*u.TelegramID] {
				seen[*u.TelegramID] = true
				out = append(out, *u.TelegramID)
			}
		}
		if offset+len(users) >= total {
			break
		}
	}
	return out
}

func (m *Manager) langForTelegramID(ctx context.Context, tgID int64) string {
	u, err := m.store.GetUserByTelegramID(ctx, tgID)
	if err != nil {
		return langEN
	}
	return normalizeLang(u.Language)
}
