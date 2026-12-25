// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/plugins"
)

const alertCooldown = 30 * time.Second

func (m *Manager) runAlertLoop(ctx context.Context) {
	if m.bus == nil {
		return
	}
	ch, unsub := m.bus.Subscribe(64)
	defer unsub()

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
	case "node.offline", "node.online", "node.reconcile_error", "node.reconcile_recovered", "node.audit_warn":
		if !cfg.AlertsEnabled || !m.allowAlert(ev.Type+":"+ev.NodeID) {
			return
		}
		icon := "ℹ️"
		switch {
		case ev.Type == "node.offline" || ev.Type == "node.reconcile_error" || ev.Severity == "crit":
			icon = "🔴"
		case ev.Type == "node.online" || ev.Type == "node.reconcile_recovered":
			icon = "🟢"
		case ev.Severity == "warn":
			icon = "⚠️"
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_fleet", icon, esc(ev.Message)), nil)
		}

	case "update.available":
		if !cfg.AlertsEnabled || !m.allowAlert("update.available") {
			return
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			m.sendHTML(ctx, b, chatID, tr(lang, "alert_update", esc(ev.Message)), nil)
		}

	case "request.created":
		vr, err := m.store.GetRequestByID(ctx, ev.TargetID)
		if err != nil {
			return
		}
		who := shortID(vr.UserID)
		if u, uErr := m.store.GetUserByID(ctx, vr.UserID); uErr == nil {
			who = formatUserHandle(u)
		}
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			lang := m.langForTelegramID(ctx, chatID)
			kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
				{
					{Text: tr(lang, "btn_approve"), CallbackData: "req:approve:" + vr.ID},
					{Text: tr(lang, "btn_reject"), CallbackData: "req:reject:" + vr.ID},
				},
			}}
			m.sendHTML(ctx, b, chatID, tr(lang, "req_card_admin", who, esc(vr.Label), string(vr.DeviceType)), kb)
		}

	case "ticket.created", "ticket.user_reply":
		for _, chatID := range m.collectAdminChatIDs(ctx, &cfg) {
			kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
				{{Text: "🎫 #" + shortID(ev.TargetID), CallbackData: "tk:view:" + ev.TargetID}},
			}}
			msg := fmt.Sprintf("🎫 <b>Ticket #%s</b>\n%s", shortID(ev.TargetID), esc(ev.Message))
			m.sendHTML(ctx, b, chatID, msg, kb)
		}

	case "ticket.replied":
		m.notifyTicketReplyToUser(ctx, b, ev.TargetID, ev.Message)

	case "request.updated":
		if vr, err := m.store.GetRequestByID(ctx, ev.TargetID); err == nil {
			m.notifyRequestDecision(ctx, b, vr)
		}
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
	users, _, err := m.store.ListUsers(ctx, "", 100, 0)
	if err == nil {
		for i := range users {
			u := &users[i]
			if u.IsAdmin && u.TelegramID != nil && *u.TelegramID > 0 && !seen[*u.TelegramID] {
				seen[*u.TelegramID] = true
				out = append(out, *u.TelegramID)
			}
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
