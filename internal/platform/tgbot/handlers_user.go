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
	user, isAdmin, err := m.ensureUser(ctx, msg.From)
	if err != nil {
		m.sendHTML(ctx, b, msg.Chat.ID, tr(langEN, "err_generic"), nil)
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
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
	m.sendMainMenu(ctx, b, msg.Chat.ID, user, isAdmin)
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
		if strings.HasPrefix(arg, "weblogin_") {
			code := strings.TrimPrefix(arg, "weblogin_")
			m.handleWebLoginCode(ctx, b, chatID, user, code)
			return
		}
		m.sendMainMenu(ctx, b, chatID, user, isAdmin)
	case "/help":
		m.sendHTML(ctx, b, chatID, tr(user.Language, "help"), m.mainMenuMarkup(user.Language, isAdmin))
	case "/lang":
		m.toggleLanguage(ctx, b, chatID, user, isAdmin)
	case "/configs":
		m.showUserConfigs(ctx, b, chatID, user)
	case "/apps":
		m.showClientApps(ctx, b, chatID, user)
	case "/request":
		m.startRequestFlow(ctx, b, chatID, user)
	case "/support":
		m.showUserTickets(ctx, b, chatID, user)
	case "/admin":
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminMenu(ctx, b, chatID, user)
	case "/weblogin", "/otp":
		if arg == "" {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "otp_usage"), nil)
			return
		}
		m.handleWebLoginCode(ctx, b, chatID, user, arg)
	case "/cancel":
		m.sendHTML(ctx, b, chatID, tr(user.Language, "cancelled"), m.mainMenuMarkup(user.Language, isAdmin))
	default:
		m.sendMainMenu(ctx, b, chatID, user, isAdmin)
	}
}

func (m *Manager) handleCallback(ctx context.Context, b *bot.Bot, cq *models.CallbackQuery) {
	_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
	chatID := callbackChatID(cq)
	if chatID == 0 {
		return
	}
	user, isAdmin, err := m.ensureUser(ctx, &cq.From)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(langEN, "err_generic"), nil)
		return
	}
	data := cq.Data
	switch {
	case data == "menu:main":
		m.states.Clear(cq.From.ID)
		m.sendMainMenu(ctx, b, chatID, user, isAdmin)
	case data == "menu:configs":
		m.showUserConfigs(ctx, b, chatID, user)
	case data == "menu:apps":
		m.showClientApps(ctx, b, chatID, user)
	case data == "menu:request":
		m.startRequestFlow(ctx, b, chatID, user)
	case data == "menu:support":
		m.showUserTickets(ctx, b, chatID, user)
	case data == "menu:lang":
		m.toggleLanguage(ctx, b, chatID, user, isAdmin)
	case data == "menu:cancel":
		m.states.Clear(cq.From.ID)
		m.sendHTML(ctx, b, chatID, tr(user.Language, "cancelled"), m.mainMenuMarkup(user.Language, isAdmin))
	case strings.HasPrefix(data, "cfg:show:"):
		m.showConfigDetail(ctx, b, chatID, user, strings.TrimPrefix(data, "cfg:show:"))
	case strings.HasPrefix(data, "cfg:conf:"):
		m.sendPeerConfDocument(ctx, b, chatID, user, strings.TrimPrefix(data, "cfg:conf:"))
	case strings.HasPrefix(data, "req:"):
		m.handleRequestCallback(ctx, b, chatID, user, isAdmin, data)
	case strings.HasPrefix(data, "tk:"):
		m.handleTicketCallback(ctx, b, chatID, user, isAdmin, data)
	case strings.HasPrefix(data, "adm:"):
		m.handleAdminCallback(ctx, b, chatID, user, isAdmin, data)
	case strings.HasPrefix(data, "otp:"):
		m.handleOTPCallback(ctx, b, chatID, user, data)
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
	}
}

func (m *Manager) ensureUser(ctx context.Context, from *models.User) (*domain.User, bool, error) {
	u, err := m.store.GetUserByTelegramID(ctx, from.ID)
	if err != nil {
		tgID := from.ID
		u = &domain.User{
			TelegramID: &tgID,
			Username:   from.Username,
			FirstName:  from.FirstName,
			Language:   normalizeLang(from.LanguageCode),
		}
		if createErr := m.store.CreateUser(ctx, u); createErr != nil {
			return nil, false, createErr
		}
	} else if u.Username != from.Username || u.FirstName != from.FirstName {
		u.Username = from.Username
		u.FirstName = from.FirstName
		_ = m.store.UpdateUser(ctx, u)
	}
	return u, m.isTelegramAdmin(ctx, from.ID, u), nil
}

func (m *Manager) isTelegramAdmin(ctx context.Context, tgID int64, u *domain.User) bool {
	_, cfg := m.getActive()
	if cfg.AdminIDs[tgID] || (u != nil && u.IsAdmin) {
		return true
	}
	if _, err := m.store.GetAdminByTelegramID(ctx, tgID); err == nil {
		return true
	}
	return false
}

func (m *Manager) mainMenuMarkup(lang string, isAdmin bool) *models.InlineKeyboardMarkup {
	rows := [][]models.InlineKeyboardButton{
		{{Text: tr(lang, "btn_configs"), CallbackData: "menu:configs"}, {Text: tr(lang, "btn_request"), CallbackData: "menu:request"}},
		{{Text: tr(lang, "btn_apps"), CallbackData: "menu:apps"}, {Text: tr(lang, "btn_support"), CallbackData: "menu:support"}},
		{{Text: tr(lang, "btn_lang"), CallbackData: "menu:lang"}},
	}
	if isAdmin {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: tr(lang, "btn_admin"), CallbackData: "adm:menu"},
		})
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (m *Manager) sendMainMenu(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool) {
	m.sendHTML(ctx, b, chatID, tr(user.Language, "welcome"), m.mainMenuMarkup(user.Language, isAdmin))
}

func (m *Manager) toggleLanguage(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool) {
	if normalizeLang(user.Language) == langRU {
		user.Language = langEN
	} else {
		user.Language = langRU
	}
	_ = m.store.UpdateUser(ctx, user)
	m.sendHTML(ctx, b, chatID, tr(user.Language, "lang_switched"), m.mainMenuMarkup(user.Language, isAdmin))
}

func callbackChatID(cq *models.CallbackQuery) int64 {
	if cq.Message.Message != nil && cq.Message.Message.Chat.ID != 0 {
		return cq.Message.Message.Chat.ID
	}
	if cq.Message.InaccessibleMessage != nil && cq.Message.InaccessibleMessage.Chat.ID != 0 {
		return cq.Message.InaccessibleMessage.Chat.ID
	}
	return cq.From.ID
}
