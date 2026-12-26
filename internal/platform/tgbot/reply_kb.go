// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"strings"

	"github.com/go-telegram/bot/models"
)

type replyAction string

const (
	actNone       replyAction = ""
	actConfigs    replyAction = "configs"
	actRequest    replyAction = "request"
	actApps       replyAction = "apps"
	actSupport    replyAction = "support"
	actAdminPeers replyAction = "adm_peers"
	actAdminFleet replyAction = "adm_fleet"
	actAdminUsers replyAction = "adm_users"
	actAdminInbox replyAction = "adm_inbox"
	actAdminMenu  replyAction = "adm_menu"
)

// Persistent ReplyKeyboard labels (bot-identity § 5.1: <= 18 chars at 2/row,
// 1 primary CTA, 0 danger buttons, no dynamic counters).
const (
	btnRUConfigs    = "🔐 Мои конфиги"
	btnRURequest    = "🆕 Запросить VPN"
	btnRUApps       = "📱 Приложения"
	btnRUSupport    = "💬 Поддержка"
	btnRUAdminPeers = "📋 Все пиры"
	btnRUAdminFleet = "🖥 Серверы"
	btnRUAdminUsers = "👥 Клиенты"
	btnRUAdminInbox = "📥 Входящие"
	btnRUAdminMenu  = "🛡 Админка"

	btnENConfigs    = "🔐 My Configs"
	btnENRequest    = "🆕 Request VPN"
	btnENApps       = "📱 VPN Apps"
	btnENSupport    = "💬 Support"
	btnENAdminPeers = "📋 All Peers"
	btnENAdminFleet = "🖥 Servers"
	btnENAdminUsers = "👥 Users"
	btnENAdminInbox = "📥 Inbox"
	btnENAdminMenu  = "🛡 Admin"
)

var replyButtonRoutes = map[string]replyAction{
	// Current canonical labels (RU + EN)
	btnRUConfigs:    actConfigs,
	btnRURequest:    actRequest,
	btnRUApps:       actApps,
	btnRUSupport:    actSupport,
	btnRUAdminPeers: actAdminPeers,
	btnRUAdminFleet: actAdminFleet,
	btnRUAdminUsers: actAdminUsers,
	btnRUAdminInbox: actAdminInbox,
	btnRUAdminMenu:  actAdminMenu,
	btnENConfigs:    actConfigs,
	btnENRequest:    actRequest,
	btnENApps:       actApps,
	btnENSupport:    actSupport,
	btnENAdminPeers: actAdminPeers,
	btnENAdminFleet: actAdminFleet,
	btnENAdminUsers: actAdminUsers,
	btnENAdminInbox: actAdminInbox,
	btnENAdminMenu:  actAdminMenu,

	// Legacy label aliases preserved across bot upgrades (bot-identity § 5.1)
	"➕ Запросить VPN":  actRequest,
	"➕ Request VPN":    actRequest,
	"📱 Приложения VPN": actApps,
	"🛡 Админ-панель":   actAdminMenu,
	"🛡 Admin Panel":    actAdminMenu,
	"🖥 Статус флота":   actAdminFleet,
	"🖥 Fleet Status":   actAdminFleet,
}

// ReplyMenuMarkup builds the persistent role-aware ReplyKeyboardMarkup.
// Exported for bot-identity contract tests.
func ReplyMenuMarkup(lang string, isAdmin bool) *models.ReplyKeyboardMarkup {
	isRU := normalizeLang(lang) == langRU
	var rows [][]models.KeyboardButton
	if isAdmin {
		if isRU {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnRUConfigs), kbBtn(btnRUAdminPeers)},
				{kbBtn(btnRUAdminFleet), kbBtn(btnRUAdminUsers)},
				{kbBtn(btnRUAdminInbox), kbBtn(btnRUAdminMenu)},
			}
		} else {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnENConfigs), kbBtn(btnENAdminPeers)},
				{kbBtn(btnENAdminFleet), kbBtn(btnENAdminUsers)},
				{kbBtn(btnENAdminInbox), kbBtn(btnENAdminMenu)},
			}
		}
	} else {
		if isRU {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnRUConfigs), kbBtn(btnRURequest)},
				{kbBtn(btnRUApps), kbBtn(btnRUSupport)},
			}
		} else {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnENConfigs), kbBtn(btnENRequest)},
				{kbBtn(btnENApps), kbBtn(btnENSupport)},
			}
		}
	}
	return &models.ReplyKeyboardMarkup{
		Keyboard:              rows,
		ResizeKeyboard:        true,
		IsPersistent:          true,
		InputFieldPlaceholder: tr(lang, "input_placeholder"),
	}
}

func matchReplyButton(text string) (replyAction, bool) {
	act, ok := replyButtonRoutes[strings.TrimSpace(text)]
	return act, ok
}
