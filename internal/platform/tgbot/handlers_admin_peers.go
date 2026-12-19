// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) showClientApps(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	isRU := normalizeLang(user.Language) == langRU
	var sb strings.Builder
	sb.WriteString(tr(user.Language, "apps_title"))
	apps := vpn.RecommendedClientApps()
	for i := range apps {
		app := &apps[i]
		note := app.NoteEN
		if isRU {
			note = app.NoteRU
		}
		badge := ""
		if app.Recommended {
			if isRU {
				badge = " ⭐ <i>(Рекомендуется)</i>"
			} else {
				badge = " ⭐ <i>(Recommended)</i>"
			}
		}
		fmt.Fprintf(&sb, "\n\n<b>%d. %s</b>%s\n%s", app.Priority, esc(app.Name), badge, esc(note))
		for _, l := range app.Links {
			fmt.Fprintf(&sb, "\n• <a href=\"%s\">%s</a>", esc(l.URL), esc(l.Platform))
		}
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_back"), CallbackData: "menu:main"}},
	}}
	m.sendHTML(ctx, b, chatID, sb.String(), kb)
}

func (m *Manager) showAdminPeers(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	peers, _, err := m.store.ListPeers(ctx, &store.PeerFilter{Limit: 25})
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(peers)+1)
	for i := range peers {
		p := &peers[i]
		owner := shortID(p.UserID)
		if u, uErr := m.store.GetUserByID(ctx, p.UserID); uErr == nil {
			owner = formatUserHandle(u)
		}
		label := fmt.Sprintf("🔐 %s · %s", p.Name, owner)
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: "adm:peer:" + p.ID}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: "adm:menu"}})
	m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_peers_title"), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) showAdminPeerDetail(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	owner := shortID(p.UserID)
	if u, uErr := m.store.GetUserByID(ctx, p.UserID); uErr == nil {
		owner = formatUserHandle(u)
	}
	msg := tr(user.Language, "admin_peer_card", esc(p.Name), owner, esc(p.AllowedIPs), string(p.Status))
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_transfer_peer"), CallbackData: "adm:xfer:" + p.ID}},
		{{Text: tr(user.Language, "btn_back"), CallbackData: "adm:peers"}},
	}}
	m.sendHTML(ctx, b, chatID, msg, kb)
}

func (m *Manager) startTransferPeer(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, peerID string) {
	if user.TelegramID == nil {
		return
	}
	m.states.Set(*user.TelegramID, &userStep{Kind: stepTransferPeer, TargetID: peerID})
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_cancel"), CallbackData: "adm:peers"}},
	}}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "transfer_ask_tgid"), kb)
}

func (m *Manager) finalizeTransferPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID, rawInput string) {
	tgID, err := strconv.ParseInt(strings.TrimSpace(rawInput), 10, 64)
	if err != nil || tgID <= 0 {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_invalid_id"), nil)
		return
	}
	peer, target, err := m.fleet.TransferPeer(ctx, peerID, "", &tgID, admin.ID, "bot")
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	m.sendHTML(ctx, b, chatID, tr(admin.Language, "transfer_done_admin", esc(peer.Name), tgID), &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(admin.Language, "btn_back"), CallbackData: "adm:peers"}},
		},
	})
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
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(target.Language, "btn_configs"), CallbackData: "cfg:show:" + peer.ID}},
		{{Text: tr(target.Language, "btn_apps"), CallbackData: "menu:apps"}},
	}}
	m.sendHTML(ctx, b, *target.TelegramID, tr(target.Language, "transfer_notify_user", esc(peer.Name)), kb)
}
