// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (m *Manager) startTransferPeer(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, peerID string) {
	if user.TelegramID == nil {
		return
	}
	m.states.Set(*user.TelegramID, &userStep{Kind: stepTransferPeer, TargetID: peerID})
	users, _, _ := m.store.ListUsers(ctx, "", 8, 0)
	rows := make([][]models.InlineKeyboardButton, 0, len(users)+1)
	for i := range users {
		u := &users[i]
		lbl := u.FirstName
		if u.Username != "" {
			lbl = "@" + u.Username
		}
		if lbl == "" {
			lbl = shortID(u.ID)
		}
		rows = append(rows, []models.InlineKeyboardButton{btnDefault("👤 "+lbl, "adm:xferto:"+u.ID)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), "adm:peer:"+peerID)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "transfer_ask_target"), inlineKB(rows...))
}

func (m *Manager) transferPeerToUserID(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, targetUserID string) {
	if admin.TelegramID == nil {
		return
	}
	st, ok := m.states.Get(*admin.TelegramID)
	if !ok || st.Kind != stepTransferPeer || st.TargetID == "" {
		cb.toast(ctx, b, tr(admin.Language, "err_generic"), true)
		return
	}
	m.states.Clear(*admin.TelegramID)
	peer, target, err := m.fleet.TransferPeer(ctx, st.TargetID, targetUserID, nil, admin.ID, contourBot)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	cb.toast(ctx, b, tr(admin.Language, "toast_done"), false)
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "transfer_done_admin", esc(peer.Name), formatUserHandle(target)), inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmPeers)},
	))
	m.notifyPeerTransferredWithBot(ctx, b, peer, target)
}

func (m *Manager) finalizeTransferPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID, rawInput string) {
	in := strings.TrimSpace(rawInput)
	var targetUserID string
	var targetTGID *int64
	if after, ok := strings.CutPrefix(in, "@"); ok {
		uname := strings.TrimSpace(after)
		if uname == "" {
			m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_invalid_id"), nil)
			return
		}
		users, _, _ := m.store.ListUsers(ctx, uname, 20, 0)
		for i := range users {
			if users[i].Username != "" && strings.EqualFold(users[i].Username, uname) {
				targetUserID = users[i].ID
				break
			}
		}
		if targetUserID == "" {
			m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_invalid_id"), nil)
			return
		}
	} else {
		tgID, err := strconv.ParseInt(in, 10, 64)
		if err != nil || tgID <= 0 {
			m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_invalid_id"), nil)
			return
		}
		targetTGID = &tgID
	}
	peer, target, err := m.fleet.TransferPeer(ctx, peerID, targetUserID, targetTGID, admin.ID, contourBot)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_done_admin", esc(peer.Name), formatUserHandle(target)), inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmPeers)},
	))
	m.notifyPeerTransferredWithBot(ctx, b, peer, target)
}

// NotifyPeerTransferred delivers a newly delegated VPN config notice to target user via Telegram.
func (m *Manager) NotifyPeerTransferred(ctx context.Context, peer *domain.Peer, target *domain.User) {
	b, _ := m.getActive()
	if b == nil {
		return
	}
	m.notifyPeerTransferredWithBot(ctx, b, peer, target)
}

func (m *Manager) notifyPeerTransferredWithBot(ctx context.Context, b *bot.Bot, peer *domain.Peer, target *domain.User) {
	if b == nil || peer == nil || target == nil || target.TelegramID == nil || *target.TelegramID <= 0 {
		return
	}
	kb := inlineKB(
		[]models.InlineKeyboardButton{btnPrimary(tr(target.Language, "btn_configs"), "cfg:show:"+peer.ID)},
		[]models.InlineKeyboardButton{btnDefault(tr(target.Language, "btn_apps"), "menu:apps")},
	)
	m.sendHTML(ctx, b, *target.TelegramID, tr(target.Language, "transfer_notify_user", esc(peer.Name)), kb)
}
