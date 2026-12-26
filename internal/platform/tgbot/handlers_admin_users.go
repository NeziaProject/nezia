// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

const adminUsersPageSize = 8

func (m *Manager) handleAdminUserCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, data string) {
	switch {
	case data == cbAdmUsers:
		m.showAdminUsersPage(ctx, b, cb.chatID, cb.msgID, admin, 0)
	case strings.HasPrefix(data, "adm:usrp:"):
		page, _ := strconv.Atoi(strings.TrimPrefix(data, "adm:usrp:"))
		m.showAdminUsersPage(ctx, b, cb.chatID, cb.msgID, admin, max(0, page))
	case strings.HasPrefix(data, "adm:usr:view:"):
		m.showAdminUserDetail(ctx, b, cb.chatID, cb.msgID, admin, strings.TrimPrefix(data, "adm:usr:view:"))
	case strings.HasPrefix(data, "adm:usr:lim:"):
		m.startEditUserLimit(ctx, b, cb.chatID, cb.msgID, admin, strings.TrimPrefix(data, "adm:usr:lim:"))
	case strings.HasPrefix(data, "adm:usr:adm:"):
		m.toggleUserAdmin(ctx, b, cb, admin, strings.TrimPrefix(data, "adm:usr:adm:"))
	}
}

func (m *Manager) showAdminUsersPage(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, page int) {
	users, total, err := m.store.ListUsers(ctx, "", adminUsersPageSize, page*adminUsersPageSize)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if total == 0 {
		kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmMenu)})
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "users_empty"), kb)
		return
	}
	month := time.Now().UTC().Format("2006-01")
	traffic, _ := m.store.ListUserMonthlyTraffic(ctx, month)

	rows := make([][]models.InlineKeyboardButton, 0, len(users)+2)
	for i := range users {
		u := &users[i]
		roleIco := "👤"
		if u.IsAdmin {
			roleIco = "🛡"
		}
		name := u.FirstName
		if u.Username != "" {
			name = "@" + u.Username
		}
		if name == "" {
			name = shortID(u.ID)
		}
		t := traffic[u.ID]
		label := fmt.Sprintf("%s %s · %s", roleIco, name, formatBytes(t.RxBytes+t.TxBytes))
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(label, "adm:usr:view:"+u.ID)})
	}
	if total > adminUsersPageSize {
		var nav []models.InlineKeyboardButton
		if page > 0 {
			nav = append(nav, btnDefault(tr(admin.Language, "btn_prev"), "adm:usrp:"+strconv.Itoa(page-1)))
		}
		if (page+1)*adminUsersPageSize < total {
			nav = append(nav, btnDefault(tr(admin.Language, "btn_next"), "adm:usrp:"+strconv.Itoa(page+1)))
		}
		if len(nav) > 0 {
			rows = append(rows, nav)
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmMenu)})
	m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "users_title", total), inlineKB(rows...))
}

func (m *Manager) showAdminUserDetail(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, userID string) {
	u, err := m.store.GetUserByID(ctx, userID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	peers, _, _ := m.store.ListPeers(ctx, &store.PeerFilter{UserID: u.ID, Limit: 50})
	now := time.Now().UTC()
	traffic, _ := m.store.ListUserMonthlyTraffic(ctx, now.Format("2006-01"))
	t := traffic[u.ID]

	tgStr := "—"
	if u.TelegramID != nil && *u.TelegramID > 0 {
		tgStr = strconv.FormatInt(*u.TelegramID, 10)
	}
	role := "user"
	if u.IsAdmin {
		role = "admin"
	}
	limitStr := tr(admin.Language, "unlimited")
	if u.MaxConfigs != nil && *u.MaxConfigs > 0 {
		limitStr = strconv.Itoa(*u.MaxConfigs)
	}

	msg := tr(admin.Language, "user_card",
		formatUserHandle(u), tgStr, role, len(peers), limitStr,
		formatBytes(t.RxBytes), formatBytes(t.TxBytes),
		esc(formatRelativeTime(admin.Language, &u.CreatedAt, now)),
	)

	rows := make([][]models.InlineKeyboardButton, 0, len(peers)+3)
	for i := range peers {
		if i >= 6 {
			break
		}
		p := &peers[i]
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(fmt.Sprintf("%s %s · %s", peerStatusIcon(p, now), p.Name, p.AllowedIPs), "adm:peer:"+p.ID),
		})
	}
	adminToggle := btnDefault(tr(admin.Language, "btn_user_admin_on"), "adm:usr:adm:"+u.ID)
	if u.IsAdmin {
		adminToggle = btnDanger(tr(admin.Language, "btn_user_admin_off"), "adm:usr:adm:"+u.ID)
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{
			btnDefault(tr(admin.Language, "btn_user_limit"), "adm:usr:lim:"+u.ID),
			adminToggle,
		},
		[]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmUsers)},
	)
	m.editOrSend(ctx, b, chatID, msgID, msg, inlineKB(rows...))
}

func (m *Manager) startEditUserLimit(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, userID string) {
	if admin.TelegramID == nil {
		return
	}
	u, err := m.store.GetUserByID(ctx, userID)
	if err != nil {
		return
	}
	m.states.Set(*admin.TelegramID, &userStep{Kind: stepUserMaxConfigs, TargetID: userID})
	kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(admin.Language, "btn_cancel"), "adm:usr:view:"+userID)})
	m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "user_ask_limit", formatUserHandle(u)), kb)
}

func (m *Manager) finalizeUserMaxConfigs(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, userID, raw string) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 || n > 1000 {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "user_limit_invalid"), nil)
		return
	}
	u, err := m.store.GetUserByID(ctx, userID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if n == 0 {
		u.MaxConfigs = nil
	} else {
		u.MaxConfigs = &n
	}
	if err = m.store.UpdateUser(ctx, u); err != nil {
		m.sendHTML(ctx, b, chatID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: admin.ID, Contour: contourBot, Action: "update_user_limit", TargetID: u.ID})
	m.sendHTML(ctx, b, chatID, tr(admin.Language, "user_limit_saved"), nil)
	m.showAdminUserDetail(ctx, b, chatID, 0, admin, u.ID)
}

func (m *Manager) toggleUserAdmin(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, userID string) {
	u, err := m.store.GetUserByID(ctx, userID)
	if err != nil {
		return
	}
	u.IsAdmin = !u.IsAdmin
	if err = m.store.UpdateUser(ctx, u); err != nil {
		cb.toast(ctx, b, tr(admin.Language, "err_generic"), true)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: admin.ID, Contour: contourBot, Action: "toggle_user_admin", TargetID: u.ID})
	cb.toast(ctx, b, tr(admin.Language, "toast_updated"), false)
	m.showAdminUserDetail(ctx, b, cb.chatID, cb.msgID, admin, u.ID)
}
