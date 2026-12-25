// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (m *Manager) handleAdminCallback(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, data string) {
	if !isAdmin {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
		return
	}
	switch {
	case data == cbAdmMenu:
		m.showAdminMenu(ctx, b, chatID, user)
	case data == "adm:fleet":
		m.showAdminFleet(ctx, b, chatID, user)
	case strings.HasPrefix(data, "adm:node:view:"):
		m.showAdminNodeDetail(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:node:view:"))
	case strings.HasPrefix(data, "adm:node:sync:"):
		m.handleAdminNodeAction(ctx, b, chatID, user, "sync", strings.TrimPrefix(data, "adm:node:sync:"))
	case strings.HasPrefix(data, "adm:node:harden:"):
		m.handleAdminNodeAction(ctx, b, chatID, user, "harden", strings.TrimPrefix(data, "adm:node:harden:"))
	case strings.HasPrefix(data, "adm:node:upgrade:"):
		m.handleAdminNodeAction(ctx, b, chatID, user, "upgrade", strings.TrimPrefix(data, "adm:node:upgrade:"))
	case data == cbAdmPeers:
		m.showAdminPeersPage(ctx, b, chatID, user, 0, "")
	case strings.HasPrefix(data, "adm:peers:"):
		m.handleAdminPeersPageCallback(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peers:"))
	case data == "adm:peernew":
		m.startAdminCreatePeer(ctx, b, chatID, user)
	case strings.HasPrefix(data, "adm:peernew:"):
		m.askAdminCreatePeerName(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peernew:"))
	case data == "adm:peersearch":
		m.startAdminPeerSearch(ctx, b, chatID, user)
	case strings.HasPrefix(data, "adm:peer:toggle:"):
		m.toggleAdminPeerStatus(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peer:toggle:"))
	case strings.HasPrefix(data, "adm:peer:reissue:"):
		m.reissueAdminPeer(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peer:reissue:"))
	case strings.HasPrefix(data, "adm:peer:del:"):
		m.confirmDeleteAdminPeer(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peer:del:"))
	case strings.HasPrefix(data, "adm:peer:delok:"):
		m.deleteAdminPeer(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peer:delok:"))
	case strings.HasPrefix(data, "adm:peer:"):
		m.showAdminPeerDetail(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:peer:"))
	case strings.HasPrefix(data, "adm:xfer:"):
		m.startTransferPeer(ctx, b, chatID, user, strings.TrimPrefix(data, "adm:xfer:"))
	case data == "adm:reqs":
		m.showAdminRequests(ctx, b, chatID, user)
	case data == "adm:tickets":
		m.showAdminTickets(ctx, b, chatID, user)
	case data == "adm:backup":
		m.sendManualBackupToChat(ctx, b, chatID, user)
	}
}

func (m *Manager) showAdminMenu(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	nodes, _ := m.store.ListNodes(ctx)
	online := 0
	for i := range nodes {
		if nodes[i].Status == domain.NodeStatusActive {
			online++
		}
	}
	reqs, _ := m.store.ListRequests(ctx, domain.RequestPending, 50, 0)
	tks, _ := m.store.ListTickets(ctx, "", domain.TicketOpen, 50, 0)

	backupBtn := "💾 Backup Now"
	if normalizeLang(user.Language) == langRU {
		backupBtn = "💾 Сделать бэкап"
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{
			{Text: tr(user.Language, "btn_fleet"), CallbackData: "adm:fleet"},
			{Text: tr(user.Language, "btn_admin_peers"), CallbackData: cbAdmPeers},
		},
		{
			{Text: tr(user.Language, "btn_inbox_reqs", len(reqs)), CallbackData: "adm:reqs"},
			{Text: tr(user.Language, "btn_inbox_tickets", len(tks)), CallbackData: "adm:tickets"},
		},
		{{Text: backupBtn, CallbackData: "adm:backup"}},
		{{Text: tr(user.Language, "btn_back"), CallbackData: "menu:main"}},
	}}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_menu", len(nodes), online, len(reqs), len(tks)), kb)
}

func (m *Manager) showAdminRequests(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	reqs, err := m.store.ListRequests(ctx, domain.RequestPending, 10, 0)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	if len(reqs) == 0 {
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(user.Language, "btn_back"), CallbackData: cbAdmMenu}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "reqs_empty"), kb)
		return
	}
	for i := range reqs {
		r := &reqs[i]
		who := shortID(r.UserID)
		if owner, uErr := m.store.GetUserByID(ctx, r.UserID); uErr == nil {
			who = formatUserHandle(owner)
		}
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: tr(user.Language, "btn_approve"), CallbackData: "req:approve:" + r.ID},
				{Text: tr(user.Language, "btn_reject"), CallbackData: "req:reject:" + r.ID},
			},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "req_card_admin", who, esc(r.Label), string(r.DeviceType)), kb)
	}
}

func (m *Manager) showAdminTickets(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	tks, err := m.store.ListTickets(ctx, "", domain.TicketOpen, 15, 0)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(tks)+1)
	for i := range tks {
		tk := &tks[i]
		label := fmt.Sprintf("🎫 #%s · %s", shortID(tk.ID), shortSubject(tk.Subject, 28))
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: "tk:view:" + tk.ID}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: cbAdmMenu}})
	m.sendHTML(ctx, b, chatID, tr(user.Language, "tickets_title"), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) handleWebLoginCode(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, rawCode string) {
	code := strings.TrimSpace(rawCode)
	if !isSixDigits(code) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_usage"), nil)
		return
	}
	ch, err := m.store.GetBotOTPByCodeHash(ctx, auth.HashToken(code))
	if err != nil || ch.Status != domain.BotOTPPending || time.Now().UTC().After(ch.ExpiresAt) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_not_found"), nil)
		return
	}
	if user.TelegramID == nil || *user.TelegramID != ch.TelegramID {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_wrong_admin"), nil)
		return
	}
	// Anti-Login-CSRF: NEVER auto-approve on /start weblogin_<code>; require explicit button click.
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{
			{Text: tr(user.Language, "otp_btn_confirm"), CallbackData: "otp:approve:" + ch.ID},
			{Text: tr(user.Language, "otp_btn_reject"), CallbackData: "otp:reject:" + ch.ID},
		},
	}}
	ua := ch.UserAgent
	if ua == "" {
		ua = "unknown"
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_prompt", esc(code), esc(ch.IPAddress), esc(ua)), kb)
}

func (m *Manager) handleOTPCallback(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, data string) {
	var (
		targetStatus domain.BotOTPStatus
		chID         string
		auditAction  string
		replyKey     string
	)
	switch {
	case strings.HasPrefix(data, "otp:approve:"):
		chID = strings.TrimPrefix(data, "otp:approve:")
		targetStatus = domain.BotOTPApproved
		auditAction = "bot_otp_approve"
		replyKey = "otp_approved"
	case strings.HasPrefix(data, "otp:reject:"):
		chID = strings.TrimPrefix(data, "otp:reject:")
		targetStatus = domain.BotOTPRejected
		auditAction = "bot_otp_reject"
		replyKey = "otp_rejected"
	default:
		return
	}

	ch, err := m.store.GetBotOTPByID(ctx, chID)
	if err != nil || ch.Status != domain.BotOTPPending || time.Now().UTC().After(ch.ExpiresAt) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_not_found"), nil)
		return
	}
	if user.TelegramID == nil || *user.TelegramID != ch.TelegramID {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_wrong_admin"), nil)
		return
	}
	if err := m.store.UpdateBotOTPStatus(ctx, ch.ID, targetStatus); err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: ch.AdminID, Contour: contourBot, Action: auditAction, TargetID: ch.ID,
	})
	m.sendHTML(ctx, b, chatID, tr(user.Language, replyKey), nil)
}

func formatUserHandle(u *domain.User) string {
	if u == nil {
		return "unknown"
	}
	if u.Username != "" {
		return "@" + esc(u.Username)
	}
	if u.FirstName != "" {
		return esc(u.FirstName)
	}
	return shortID(u.ID)
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
