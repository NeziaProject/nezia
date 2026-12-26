// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (m *Manager) dispatchReplyAction(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, act replyAction) {
	switch act {
	case actConfigs:
		m.showUserConfigs(ctx, b, chatID, 0, user, isAdmin)
	case actRequest:
		m.startRequestFlow(ctx, b, chatID, 0, user)
	case actApps:
		m.showClientApps(ctx, b, chatID, 0, user)
	case actSupport:
		m.showUserTickets(ctx, b, chatID, 0, user)
	case actAdminPeers:
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminPeersPage(ctx, b, chatID, 0, user, peerFilterAll, "", 0, "")
	case actAdminFleet:
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminFleet(ctx, b, chatID, 0, user)
	case actAdminUsers:
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminUsersPage(ctx, b, chatID, 0, user, 0)
	case actAdminInbox:
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminInbox(ctx, b, chatID, 0, user)
	case actAdminMenu:
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.showAdminMenu(ctx, b, chatID, 0, user)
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

// sendStartAnchor implements the "Anchor + Card" pattern (bot-identity § 5.1):
// message 1 refreshes the persistent ReplyKeyboard, message 2 shows the active card.
func (m *Manager) sendStartAnchor(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool) {
	anchorKey := "anchor_user"
	if isAdmin {
		anchorKey = "anchor_admin"
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, anchorKey), ReplyMenuMarkup(user.Language, isAdmin))
	if isAdmin {
		m.showAdminMenu(ctx, b, chatID, 0, user)
		return
	}
	m.sendMainMenu(ctx, b, chatID, 0, user, isAdmin)
}

func (m *Manager) sendMainMenu(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool) {
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "welcome"), m.mainMenuMarkup(user.Language, isAdmin))
}

func (m *Manager) toggleLanguage(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool) {
	if normalizeLang(user.Language) == langRU {
		user.Language = langEN
	} else {
		user.Language = langRU
	}
	_ = m.store.UpdateUser(ctx, user)
	m.sendHTML(ctx, b, chatID, tr(user.Language, "lang_switched"), ReplyMenuMarkup(user.Language, isAdmin))
	if msgID > 0 {
		if isAdmin {
			m.showAdminMenu(ctx, b, chatID, msgID, user)
		} else {
			m.sendMainMenu(ctx, b, chatID, msgID, user, isAdmin)
		}
	}
}

func (m *Manager) mainMenuMarkup(lang string, isAdmin bool) *models.InlineKeyboardMarkup {
	rows := [][]models.InlineKeyboardButton{
		{btnPrimary(tr(lang, "btn_configs"), "menu:configs"), btnDefault(tr(lang, "btn_request"), "menu:request")},
		{btnDefault(tr(lang, "btn_apps"), "menu:apps"), btnDefault(tr(lang, "btn_support"), "menu:support")},
		{btnDefault(tr(lang, "btn_lang"), "menu:lang")},
	}
	if isAdmin {
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(lang, "btn_admin"), cbAdmMenu)})
	}
	return inlineKB(rows...)
}
