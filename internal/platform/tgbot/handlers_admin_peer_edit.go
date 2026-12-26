// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (m *Manager) startRenameAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, peerID string) {
	if admin.TelegramID == nil {
		return
	}
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	m.states.Set(*admin.TelegramID, &userStep{Kind: stepPeerRename, TargetID: p.ID})
	kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(admin.Language, "btn_cancel"), "adm:peer:"+p.ID)})
	m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "peer_rename_prompt", esc(p.Name)), kb)
}

func (m *Manager) finalizeRenameAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID, rawName string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	p.Name = name
	if err = m.store.UpdatePeer(ctx, p); err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "rename_peer", TargetID: p.ID,
	})
	m.showAdminPeerDetail(ctx, b, chatID, 0, admin, p.ID)
}

func (m *Manager) cycleAdminPeerRole(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	switch p.DeviceType {
	case domain.DeviceStandard:
		p.DeviceType = domain.DeviceRouter
	case domain.DeviceRouter:
		p.DeviceType = domain.DeviceInfra
	default:
		p.DeviceType = domain.DeviceStandard
	}
	if err = m.store.UpdatePeer(ctx, p); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "change_peer_role", TargetID: p.ID,
	})
	cb.toast(ctx, b, tr(admin.Language, "toast_updated"), false)
	m.showAdminPeerDetail(ctx, b, cb.chatID, cb.msgID, admin, p.ID)
}
