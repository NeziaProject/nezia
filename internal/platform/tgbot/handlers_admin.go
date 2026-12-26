// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

func (m *Manager) handleAdminCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, isAdmin bool, data string) {
	if !isAdmin {
		cb.toast(ctx, b, tr(user.Language, "admin_denied"), true)
		return
	}
	switch {
	case data == cbAdmMenu:
		m.showAdminMenu(ctx, b, cb.chatID, cb.msgID, user)
	case data == "adm:switch_admin":
		m.switchToAdminMode(ctx, b, cb.chatID, user)
	case data == "adm:switch_client":
		m.switchToClientMode(ctx, b, cb.chatID, user, isAdmin)
	case data == cbAdmInvites || strings.HasPrefix(data, "adm:inv"):
		m.handleAdminInviteCallback(ctx, b, cb, user, data)
	case data == cbAdmInbox:
		m.showAdminInbox(ctx, b, cb.chatID, cb.msgID, user)
	case data == "adm:fleet":
		m.showAdminFleet(ctx, b, cb.chatID, cb.msgID, user)
	case strings.HasPrefix(data, "adm:node:"):
		m.handleAdminNodeCallback(ctx, b, cb, user, strings.TrimPrefix(data, "adm:node:"))
	case data == cbAdmPeers || strings.HasPrefix(data, "adm:peers:") || strings.HasPrefix(data, "adm:peer") || strings.HasPrefix(data, "adm:xfer"):
		m.handleAdminPeerCallback(ctx, b, cb, user, data)
	case data == cbAdmUsers || strings.HasPrefix(data, "adm:usr"):
		m.handleAdminUserCallback(ctx, b, cb, user, data)
	case data == "adm:reqs" || strings.HasPrefix(data, "adm:req:"):
		m.handleAdminRequestViewCallback(ctx, b, cb, user, data)
	case data == "adm:tickets":
		m.showAdminTickets(ctx, b, cb.chatID, cb.msgID, user)
	case data == "adm:updates" || data == "adm:cpota" || data == "adm:upgagents":
		m.handleAdminUpdatesCallback(ctx, b, cb, user, data)
	case data == "adm:backups" || data == "adm:backup" || data == "adm:backup:tg" || data == "adm:backup:s3":
		m.handleAdminBackupsCallback(ctx, b, cb, user, data)
	}
}

func (m *Manager) showAdminMenu(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	nodes, _ := m.store.ListNodes(ctx)
	onlineNodes := 0
	for i := range nodes {
		if nodes[i].Status == domain.NodeStatusActive {
			onlineNodes++
		}
	}
	now := time.Now().UTC()
	peers, _, _ := m.store.ListPeers(ctx, &store.PeerFilter{Limit: 500})
	monthly, _ := m.store.ListPeerMonthlyTraffic(ctx, now.Format("2006-01"))
	activePeers, onlinePeers := 0, 0
	var totalRx, totalTx int64
	type consumer struct {
		name  string
		total int64
	}
	consumers := make([]consumer, 0, len(peers))
	for i := range peers {
		p := &peers[i]
		if p.DeviceType == domain.DeviceInfra {
			continue
		}
		if p.Status == domain.PeerStatusActive || p.Status == domain.PeerStatusProvisioning {
			activePeers++
			if peerOnline(p, now) {
				onlinePeers++
			}
		}
		if t, ok := monthly[p.ID]; ok {
			totalRx += t.RxBytes
			totalTx += t.TxBytes
			if sum := t.RxBytes + t.TxBytes; sum > 0 {
				consumers = append(consumers, consumer{name: p.Name, total: sum})
			}
		}
	}
	reqs, _ := m.store.ListRequests(ctx, domain.RequestPending, 50, 0)
	tks, _ := m.store.ListTickets(ctx, "", domain.TicketOpen, 50, 0)

	var sb strings.Builder
	sb.WriteString(tr(user.Language, "admin_menu",
		esc(buildinfo.Version), onlineNodes, len(nodes),
		activePeers, onlinePeers, formatBytes(totalRx), formatBytes(totalTx),
		len(reqs), len(tks),
	))
	if len(consumers) > 0 {
		sort.Slice(consumers, func(i, j int) bool { return consumers[i].total > consumers[j].total })
		limit := min(5, len(consumers))
		sb.WriteString(tr(user.Language, "admin_top_consumers"))
		for i := range limit {
			fmt.Fprintf(&sb, "\n%d. %s — <code>%s</code>", i+1, esc(consumers[i].name), formatBytes(consumers[i].total))
		}
	}

	inboxCount := len(reqs) + len(tks)
	kb := inlineKB(
		[]models.InlineKeyboardButton{
			btnPrimary(tr(user.Language, "btn_fleet"), "adm:fleet"),
			btnDefault(tr(user.Language, "btn_admin_peers"), cbAdmPeers),
		},
		[]models.InlineKeyboardButton{
			btnDefault(tr(user.Language, "btn_admin_users"), cbAdmUsers),
			btnDefault(tr(user.Language, "btn_admin_invites"), cbAdmInvites),
		},
		[]models.InlineKeyboardButton{
			btnDefault(tr(user.Language, "btn_admin_inbox", inboxCount), cbAdmInbox),
			btnDefault(tr(user.Language, "btn_admin_updates"), "adm:updates"),
		},
		[]models.InlineKeyboardButton{
			btnDefault(tr(user.Language, "btn_admin_backups"), "adm:backups"),
			btnDefault(tr(user.Language, "btn_lang"), "menu:lang"),
		},
		[]models.InlineKeyboardButton{
			btnDefault(tr(user.Language, "btn_switch_client"), "adm:switch_client"),
			btnDefault(tr(user.Language, "btn_apps"), "menu:apps"),
		},
	)
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), kb)
}

func (m *Manager) showAdminInbox(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	reqs, _ := m.store.ListRequests(ctx, domain.RequestPending, 50, 0)
	tks, _ := m.store.ListTickets(ctx, "", domain.TicketOpen, 50, 0)
	kb := inlineKB(
		[]models.InlineKeyboardButton{
			btnPrimary(tr(user.Language, "btn_inbox_reqs", len(reqs)), "adm:reqs"),
			btnDefault(tr(user.Language, "btn_inbox_tickets", len(tks)), "adm:tickets"),
		},
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)},
	)
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "inbox_title", len(reqs), len(tks)), kb)
}

func (m *Manager) showAdminTickets(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	tks, err := m.store.ListTickets(ctx, "", domain.TicketOpen, 15, 0)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(tks)+1)
	for i := range tks {
		tk := &tks[i]
		label := fmt.Sprintf("💬 #%s · %s", shortID(tk.ID), shortSubject(tk.Subject, 28))
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(label, "tk:view:"+tk.ID)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmInbox)})
	title := tr(user.Language, "tickets_title")
	if len(tks) == 0 {
		title += "\n" + tr(user.Language, "tickets_empty")
	}
	m.editOrSend(ctx, b, chatID, msgID, title, inlineKB(rows...))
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
	kb := inlineKB([]models.InlineKeyboardButton{
		btnSuccess(tr(user.Language, "otp_btn_confirm"), "otp:approve:"+ch.ID),
		btnDanger(tr(user.Language, "otp_btn_reject"), "otp:reject:"+ch.ID),
	})
	ua := ch.UserAgent
	if ua == "" {
		ua = "unknown"
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_prompt", esc(code), esc(ch.IPAddress), esc(ua)), kb)
}

func (m *Manager) handleOTPCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, data string) {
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
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "otp_not_found"), nil)
		return
	}
	if user.TelegramID == nil || *user.TelegramID != ch.TelegramID {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "otp_wrong_admin"), nil)
		return
	}
	if err := m.store.UpdateBotOTPStatus(ctx, ch.ID, targetStatus); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: ch.AdminID, Contour: contourBot, Action: auditAction, TargetID: ch.ID,
	})
	cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, replyKey), nil)
}
