// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"strings"

	"github.com/go-telegram/bot/models"
)

type replyAction string

const (
	actNone         replyAction = ""
	actConfigs      replyAction = "configs"
	actRequest      replyAction = "request"
	actApps         replyAction = "apps"
	actSupport      replyAction = "support"
	actAdminPeers   replyAction = "adm_peers"
	actAdminFleet   replyAction = "adm_fleet"
	actAdminUsers   replyAction = "adm_users"
	actAdminInvites replyAction = "adm_invites"
	actAdminInbox   replyAction = "adm_inbox"
	actAdminMenu    replyAction = "adm_menu"
	actSwitchClient replyAction = "switch_client"
	actSwitchAdmin  replyAction = "switch_admin"
)

// Persistent ReplyKeyboard labels (bot-identity § 5.1: <= 18 chars at 2/row,
// 1 primary CTA, 0 danger buttons, no dynamic counters).
const (
	btnRUConfigs      = "🔐 Мои конфиги"
	btnRURequest      = "🆕 Запросить VPN"
	btnRUApps         = "📱 Приложения"
	btnRUSupport      = "💬 Поддержка"
	btnRUAdminPeers   = "📋 Пиры"
	btnRUAdminFleet   = "🖥 Серверы"
	btnRUAdminUsers   = "👥 Клиенты"
	btnRUAdminInvites = "🎟 Инвайты"
	btnRUAdminMenu    = "🛡 Панель"
	btnRUSwitchClient = "👤 Режим клиента"
	btnRUSwitchAdmin  = "🛡 В админку"

	btnENConfigs      = "🔐 My Configs"
	btnENRequest      = "🆕 Request VPN"
	btnENApps         = "📱 VPN Apps"
	btnENSupport      = "💬 Support"
	btnENAdminPeers   = "📋 Peers"
	btnENAdminFleet   = "🖥 Servers"
	btnENAdminUsers   = "👥 Users"
	btnENAdminInvites = "🎟 Invites"
	btnENAdminMenu    = "🛡 Panel"
	btnENSwitchClient = "👤 Client Mode"
	btnENSwitchAdmin  = "🛡 Admin Mode"
)

var replyButtonRoutes = map[string]replyAction{
	// Current canonical labels (RU + EN)
	btnRUConfigs:      actConfigs,
	btnRURequest:      actRequest,
	btnRUApps:         actApps,
	btnRUSupport:      actSupport,
	btnRUAdminPeers:   actAdminPeers,
	btnRUAdminFleet:   actAdminFleet,
	btnRUAdminUsers:   actAdminUsers,
	btnRUAdminInvites: actAdminInvites,
	btnRUAdminMenu:    actAdminMenu,
	btnRUSwitchClient: actSwitchClient,
	btnRUSwitchAdmin:  actSwitchAdmin,
	btnENConfigs:      actConfigs,
	btnENRequest:      actRequest,
	btnENApps:         actApps,
	btnENSupport:      actSupport,
	btnENAdminPeers:   actAdminPeers,
	btnENAdminFleet:   actAdminFleet,
	btnENAdminUsers:   actAdminUsers,
	btnENAdminInvites: actAdminInvites,
	btnENAdminMenu:    actAdminMenu,
	btnENSwitchClient: actSwitchClient,
	btnENSwitchAdmin:  actSwitchAdmin,

	// Legacy label aliases preserved across bot upgrades (bot-identity § 5.1)
	"📋 Все пиры":       actAdminPeers,
	"📋 All Peers":      actAdminPeers,
	"📥 Входящие":       actAdminInbox,
	"📥 Inbox":          actAdminInbox,
	"🛡 Админка":        actAdminMenu,
	"🛡 Admin":          actAdminMenu,
	"➕ Запросить VPN":  actRequest,
	"➕ Request VPN":    actRequest,
	"📱 Приложения VPN": actApps,
	"🛡 Админ-панель":   actAdminMenu,
	"🛡 Admin Panel":    actAdminMenu,
	"🖥 Статус флота":   actAdminFleet,
	"🖥 Fleet Status":   actAdminFleet,
}

// ReplyMenuMarkup builds the persistent role-aware ReplyKeyboardMarkup in default mode.
// Exported for bot-identity contract tests.
func ReplyMenuMarkup(lang string, isAdmin bool) *models.ReplyKeyboardMarkup {
	return ReplyMenuMarkupForMode(lang, isAdmin, false)
}

// ReplyMenuMarkupForMode builds the persistent ReplyKeyboardMarkup supporting
// explicit Admin <-> Client mode switching for administrator accounts.
func ReplyMenuMarkupForMode(lang string, isAdmin, clientMode bool) *models.ReplyKeyboardMarkup {
	isRU := normalizeLang(lang) == langRU
	var rows [][]models.KeyboardButton
	if isAdmin && !clientMode {
		if isRU {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnRUAdminPeers), kbBtn(btnRUAdminUsers)},
				{kbBtn(btnRUAdminInvites), kbBtn(btnRUAdminFleet)},
				{kbBtn(btnRUAdminMenu), kbBtn(btnRUSwitchClient)},
			}
		} else {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnENAdminPeers), kbBtn(btnENAdminUsers)},
				{kbBtn(btnENAdminInvites), kbBtn(btnENAdminFleet)},
				{kbBtn(btnENAdminMenu), kbBtn(btnENSwitchClient)},
			}
		}
	} else {
		if isRU {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnRUConfigs), kbBtn(btnRURequest)},
				{kbBtn(btnRUApps), kbBtn(btnRUSupport)},
			}
			if isAdmin {
				rows = append(rows, []models.KeyboardButton{kbBtn(btnRUSwitchAdmin)})
			}
		} else {
			rows = [][]models.KeyboardButton{
				{kbBtnPrimary(btnENConfigs), kbBtn(btnENRequest)},
				{kbBtn(btnENApps), kbBtn(btnENSupport)},
			}
			if isAdmin {
				rows = append(rows, []models.KeyboardButton{kbBtn(btnENSwitchAdmin)})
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
