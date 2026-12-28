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

func (m *Manager) handleUpdate(ctx context.Context, b *bot.Bot, upd *models.Update) {
	if upd == nil {
		return
	}
	if upd.CallbackQuery != nil {
		m.handleCallback(ctx, b, upd.CallbackQuery)
		return
	}
	if upd.Message != nil && upd.Message.From != nil {
		m.handleMessage(ctx, b, upd.Message)
	}
}

func (m *Manager) handleMessage(ctx context.Context, b *bot.Bot, msg *models.Message) {
	// Refuse group/channel chats so VPN secrets, OTPs, and backups can never leak outside DMs (H-30).
	if msg.Chat.Type != "" && msg.Chat.Type != models.ChatTypePrivate {
		return
	}
	user, isAdmin, err := m.ensureUser(ctx, msg.From)
	if err != nil {
		m.sendHTML(ctx, b, msg.Chat.ID, tr(langEN, "err_generic"), nil)
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}

	// Emergency exit priority (bot-identity § 5.1): ReplyKeyboard buttons MUST
	// supersede any active FSM input step and clear pending state immediately.
	if act, ok := matchReplyButton(text); ok {
		m.states.Clear(msg.From.ID)
		m.dispatchReplyAction(ctx, b, msg.Chat.ID, user, isAdmin, act)
		return
	}

	if strings.HasPrefix(text, "/") {
		m.states.Clear(msg.From.ID)
		m.handleCommand(ctx, b, msg.Chat.ID, user, isAdmin, text)
		return
	}

	if st, ok := m.states.Get(msg.From.ID); ok {
		m.handleFSMInput(ctx, b, msg.Chat.ID, user, isAdmin, &st, text)
		return
	}

	// Convenience for linked admins: accept bare 6-digit Web OTP code directly.
	if isAdmin && isSixDigits(text) {
		m.handleWebLoginCode(ctx, b, msg.Chat.ID, user, text)
		return
	}
	m.sendStartAnchor(ctx, b, msg.Chat.ID, user, isAdmin)
}

func (m *Manager) handleCommand(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, text string) {
	fields := strings.Fields(text)
	cmd := strings.ToLower(fields[0])
	if idx := strings.IndexByte(cmd, '@'); idx > 0 {
		cmd = cmd[:idx]
	}
	arg := ""
	if len(fields) > 1 {
		arg = strings.TrimSpace(strings.Join(fields[1:], " "))
	}

	switch cmd {
	case "/start":
		if after, ok := strings.CutPrefix(arg, "weblogin_"); ok {
			m.handleWebLoginCode(ctx, b, chatID, user, after)
			return
		}
		if after, ok := strings.CutPrefix(arg, "inv_"); ok {
			m.handleInviteDeepLink(ctx, b, chatID, user, isAdmin, after)
			return
		}
		m.sendStartAnchor(ctx, b, chatID, user, isAdmin)
	case "/help":
		m.sendHTML(ctx, b, chatID, tr(user.Language, "help"), m.replyMarkupFor(user, isAdmin))
	case "/lang":
		m.toggleLanguage(ctx, b, chatID, 0, user, isAdmin)
	case "/configs":
		m.showUserConfigs(ctx, b, chatID, 0, user, isAdmin)
	case "/apps":
		m.showClientApps(ctx, b, chatID, 0, user)
	case "/request":
		m.startRequestFlow(ctx, b, chatID, 0, user)
	case "/support":
		m.showUserTickets(ctx, b, chatID, 0, user)
	case "/admin":
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.switchToAdminMode(ctx, b, chatID, user)
	case "/backup":
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.sendManualBackupToChat(ctx, b, chatID, user)
	case "/weblogin", "/otp":
		if arg == "" {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_usage"), nil)
			return
		}
		m.handleWebLoginCode(ctx, b, chatID, user, arg)
	case "/cancel":
		m.sendHTML(ctx, b, chatID, tr(user.Language, "cancelled"), m.replyMarkupFor(user, isAdmin))
	default:
		m.sendStartAnchor(ctx, b, chatID, user, isAdmin)
	}
}

func (m *Manager) handleCallback(ctx context.Context, b *bot.Bot, cq *models.CallbackQuery) {
	cb := newCBCtx(cq)
	defer cb.ack(ctx, b)
	if cb.chatID == 0 {
		return
	}
	if cq.Message.Message != nil && cq.Message.Message.Chat.Type != "" && cq.Message.Message.Chat.Type != models.ChatTypePrivate {
		return
	}
	user, isAdmin, err := m.ensureUser(ctx, &cq.From)
	if err != nil {
		m.sendHTML(ctx, b, cb.chatID, tr(langEN, "err_generic"), nil)
		return
	}
	data := cq.Data
	switch {
	case data == "menu:main":
		m.states.Clear(cq.From.ID)
		m.sendMainMenu(ctx, b, cb.chatID, cb.msgID, user, isAdmin)
	case data == "menu:configs":
		m.showUserConfigs(ctx, b, cb.chatID, cb.msgID, user, isAdmin)
	case data == "menu:apps":
		m.showClientApps(ctx, b, cb.chatID, cb.msgID, user)
	case data == "menu:request":
		m.startRequestFlow(ctx, b, cb.chatID, cb.msgID, user)
	case data == "menu:support":
		m.showUserTickets(ctx, b, cb.chatID, cb.msgID, user)
	case data == "menu:lang":
		m.toggleLanguage(ctx, b, cb.chatID, cb.msgID, user, isAdmin)
		cb.toast(ctx, b, tr(user.Language, "toast_updated"), false)
	case data == "menu:cancel":
		m.states.Clear(cq.From.ID)
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "cancelled"), m.mainMenuMarkup(user.Language, isAdmin))
	case strings.HasPrefix(data, "cfg:"):
		m.handleConfigCallback(ctx, b, cb, user, isAdmin, data)
	case strings.HasPrefix(data, "req:"):
		m.handleRequestCallback(ctx, b, cb, user, isAdmin, data)
	case strings.HasPrefix(data, "tk:"):
		m.handleTicketCallback(ctx, b, cb, user, isAdmin, data)
	case strings.HasPrefix(data, "adm:"):
		m.handleAdminCallback(ctx, b, cb, user, isAdmin, data)
	case strings.HasPrefix(data, "otp:"):
		m.handleOTPCallback(ctx, b, cb, user, data)
	}
}

func (m *Manager) handleFSMInput(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, st *userStep, text string) {
	m.states.Clear(*user.TelegramID)
	switch st.Kind {
	case stepRequestLabel:
		m.submitVPNRequest(ctx, b, chatID, user, st.DeviceType, text)
	case stepTicketText:
		m.submitNewTicket(ctx, b, chatID, user, st.Category, text)
	case stepTicketReply:
		m.submitTicketReply(ctx, b, chatID, user, isAdmin, st.TargetID, text)
	case stepRejectReason:
		if isAdmin {
			m.finalizeRejectRequest(ctx, b, chatID, user, st.TargetID, text)
		}
	case stepTransferPeer:
		if isAdmin {
			m.finalizeTransferPeer(ctx, b, chatID, user, st.TargetID, text)
		}
	case stepAdminCreatePeer:
		if isAdmin {
			m.finalizeAdminCreatePeer(ctx, b, chatID, user, st, text)
		}
	case stepAdminPeerSearch:
		if isAdmin {
			m.showAdminPeersPage(ctx, b, chatID, 0, user, peerFilterAll, "", 0, text)
		}
	case stepUserMaxConfigs:
		if isAdmin {
			m.finalizeUserMaxConfigs(ctx, b, chatID, user, st.TargetID, text)
		}
	case stepPeerRename:
		if isAdmin {
			m.finalizeRenameAdminPeer(ctx, b, chatID, user, st.TargetID, text)
		}
	}
}
