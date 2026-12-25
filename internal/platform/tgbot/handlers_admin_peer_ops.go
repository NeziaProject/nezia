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
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const adminPeersPageSize = 10

func (m *Manager) handleAdminPeersPageCallback(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, rawPage string) {
	page, err := strconv.Atoi(rawPage)
	if err != nil || page < 0 {
		page = 0
	}
	m.showAdminPeersPage(ctx, b, chatID, user, page, "")
}

func (m *Manager) showAdminPeersPage(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, page int, query string) {
	peers, total, err := m.store.ListPeers(ctx, &store.PeerFilter{
		Query:  strings.TrimSpace(query),
		Limit:  adminPeersPageSize,
		Offset: page * adminPeersPageSize,
	})
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	isRU := normalizeLang(user.Language) == langRU
	newLbl, searchLbl := "➕ New Peer", "🔍 Search"
	if isRU {
		newLbl, searchLbl = "➕ Новый пир", "🔍 Поиск"
	}
	rows := [][]models.InlineKeyboardButton{
		{
			{Text: newLbl, CallbackData: "adm:peernew"},
			{Text: searchLbl, CallbackData: "adm:peersearch"},
		},
	}
	for i := range peers {
		p := &peers[i]
		stIcon := "🟢"
		if p.Status == domain.PeerStatusDisabled || p.Status == domain.PeerStatusExpired {
			stIcon = "⏸"
		}
		label := fmt.Sprintf("%s %s · %s", stIcon, p.Name, p.AllowedIPs)
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: "adm:peer:" + p.ID}})
	}
	if query == "" && total > adminPeersPageSize {
		var nav []models.InlineKeyboardButton
		if page > 0 {
			nav = append(nav, models.InlineKeyboardButton{Text: "⬅️", CallbackData: fmt.Sprintf("adm:peers:%d", page-1)})
		}
		if (page+1)*adminPeersPageSize < total {
			nav = append(nav, models.InlineKeyboardButton{Text: "➡️", CallbackData: fmt.Sprintf("adm:peers:%d", page+1)})
		}
		if len(nav) > 0 {
			rows = append(rows, nav)
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: cbAdmMenu}})
	title := fmt.Sprintf("%s (%d)", tr(user.Language, "admin_peers_title"), total)
	if query != "" {
		title += fmt.Sprintf("\n🔍 <code>%s</code>", esc(query))
	}
	m.sendHTML(ctx, b, chatID, title, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) startAdminPeerSearch(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	if user.TelegramID == nil {
		return
	}
	m.states.Set(*user.TelegramID, &userStep{Kind: stepAdminPeerSearch})
	msg := "Send peer name or IP to search:"
	if normalizeLang(user.Language) == langRU {
		msg = "Отправьте имя или IP пира для поиска:"
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_cancel"), CallbackData: cbAdmPeers}},
	}}
	m.sendHTML(ctx, b, chatID, msg, kb)
}

func (m *Manager) startAdminCreatePeer(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	nodes, err := m.store.ListNodes(ctx)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	var candidates []domain.Node
	for i := range nodes {
		if nodes[i].Role != domain.NodeRoleRelay {
			candidates = append(candidates, nodes[i])
		}
	}
	if len(candidates) == 0 {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "fleet_empty"), nil)
		return
	}
	if len(candidates) == 1 {
		m.askAdminCreatePeerName(ctx, b, chatID, user, candidates[0].ID)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(candidates)+1)
	for i := range candidates {
		n := &candidates[i]
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf("%s %s (%s)", nodeStatusIcon(n.Status), n.Name, n.Role),
			CallbackData: "adm:peernew:" + n.ID,
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_cancel"), CallbackData: cbAdmPeers}})
	msg := "Select target node for the new peer:"
	if normalizeLang(user.Language) == langRU {
		msg = "Выберите ноду для нового пира:"
	}
	m.sendHTML(ctx, b, chatID, msg, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) askAdminCreatePeerName(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, nodeID string) {
	if user.TelegramID == nil {
		return
	}
	m.states.Set(*user.TelegramID, &userStep{Kind: stepAdminCreatePeer, NodeID: nodeID})
	msg := "Send a name for the new VPN peer:"
	if normalizeLang(user.Language) == langRU {
		msg = "Отправьте имя для нового VPN-пира:"
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_cancel"), CallbackData: cbAdmPeers}},
	}}
	m.sendHTML(ctx, b, chatID, msg, kb)
}

func (m *Manager) finalizeAdminCreatePeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, nodeID, rawName string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = "peer"
	}
	res, err := m.fleet.ProvisionPeer(ctx, &fleet.ProvisionInput{
		UserID:     admin.ID,
		NodeID:     nodeID,
		Name:       name,
		DeviceType: domain.DeviceStandard,
		ActorID:    admin.ID,
		Contour:    contourBot,
	})
	if err != nil {
		m.sendHTML(ctx, b, chatID, "❌ "+esc(err.Error()), nil)
		return
	}
	m.showConfigDetail(ctx, b, chatID, admin, res.Peer.ID)
}

func (m *Manager) toggleAdminPeerStatus(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if p.Status == domain.PeerStatusDisabled {
		p.Status = domain.PeerStatusActive
	} else {
		p.Status = domain.PeerStatusDisabled
	}
	if err = m.store.UpdatePeer(ctx, p); err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_, _ = m.store.BumpNodeGeneration(ctx, p.NodeID)
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "toggle_peer_" + string(p.Status), TargetID: p.ID,
	})
	m.showAdminPeerDetail(ctx, b, chatID, admin, p.ID)
}

func (m *Manager) reissueAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID string) {
	res, err := m.fleet.ReissuePeer(ctx, peerID, vpn.MigrationRotateKeys, admin.ID, contourBot)
	if err != nil {
		m.sendHTML(ctx, b, chatID, "❌ "+esc(err.Error()), nil)
		return
	}
	msg := fmt.Sprintf("♻️ Keys rotated for <b>%s</b>.", esc(res.Peer.Name))
	if normalizeLang(admin.Language) == langRU {
		msg = fmt.Sprintf("♻️ Ключи для <b>%s</b> перевыпущены.", esc(res.Peer.Name))
	}
	m.sendHTML(ctx, b, chatID, msg, &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(admin.Language, "btn_back"), CallbackData: "adm:peer:" + peerID}},
		},
	})
}

func (m *Manager) confirmDeleteAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	msg := fmt.Sprintf("🗑 Delete peer <b>%s</b> (<code>%s</code>)? This cannot be undone.", esc(p.Name), esc(p.AllowedIPs))
	yesLbl := "🗑 Yes, Delete"
	if normalizeLang(admin.Language) == langRU {
		msg = fmt.Sprintf("🗑 Удалить пир <b>%s</b> (<code>%s</code>)? Это действие необратимо.", esc(p.Name), esc(p.AllowedIPs))
		yesLbl = "🗑 Да, удалить"
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{
			{Text: yesLbl, CallbackData: "adm:peer:delok:" + p.ID},
			{Text: tr(admin.Language, "btn_cancel"), CallbackData: "adm:peer:" + p.ID},
		},
	}}
	m.sendHTML(ctx, b, chatID, msg, kb)
}

func (m *Manager) deleteAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if err = m.store.DeletePeer(ctx, p.ID); err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_, _ = m.store.BumpNodeGeneration(ctx, p.NodeID)
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "delete_peer", TargetID: p.ID,
	})
	msg := fmt.Sprintf("✅ Peer <b>%s</b> deleted.", esc(p.Name))
	if normalizeLang(admin.Language) == langRU {
		msg = fmt.Sprintf("✅ Пир <b>%s</b> удалён.", esc(p.Name))
	}
	m.sendHTML(ctx, b, chatID, msg, &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(admin.Language, "btn_back"), CallbackData: cbAdmPeers}},
		},
	})
}
