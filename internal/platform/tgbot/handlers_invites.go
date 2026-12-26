// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (m *Manager) handleInviteDeepLink(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, code string) {
	res, err := m.fleet.RedeemInvite(ctx, code, user, "", contourBot)
	if err != nil {
		key := "invite_invalid"
		if errors.Is(err, domain.ErrInviteExhausted) {
			key = "invite_exhausted"
		}
		m.sendHTML(ctx, b, chatID, tr(user.Language, key), m.replyMarkupFor(user, isAdmin))
		return
	}

	key := "invite_redeemed_ok"
	if res.AlreadyRedeemed {
		key = "invite_already_redeemed"
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, key, esc(res.Peer.Name)), m.replyMarkupFor(user, isAdmin))

	// Issue an initial /sub link on first redemption if a public domain is configured.
	_, cfg := m.getActive()
	if !res.AlreadyRedeemed && cfg.PublicBaseURL != "" {
		if _, err := m.store.GetActiveDeliveryTokenByPeer(ctx, res.Peer.ID); err != nil {
			if rawTok, _, iErr := m.delivery.IssueOrRotate(ctx, res.Peer.ID, user.ID, 24*30); iErr == nil {
				subURL := cfg.PublicBaseURL + "/sub/" + rawTok
				var kb *models.InlineKeyboardMarkup
				if canCopyText(subURL) {
					kb = inlineKB([]models.InlineKeyboardButton{btnCopy(tr(user.Language, "btn_copy_sub"), subURL, stylePrimary)})
				}
				m.sendHTML(ctx, b, chatID, tr(user.Language, "config_sub_issued", esc(res.Peer.Name), esc(subURL)), kb)
			}
		}
	}
	m.showConfigDetail(ctx, b, chatID, 0, user, isAdmin, res.Peer.ID)
}

func (m *Manager) handleAdminInviteCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, data string) {
	switch {
	case data == cbAdmInvites:
		m.showAdminInvites(ctx, b, cb.chatID, cb.msgID, admin)
	case strings.HasPrefix(data, "adm:invnew:"):
		m.createQuickInvite(ctx, b, cb, admin, strings.TrimPrefix(data, "adm:invnew:"))
	case strings.HasPrefix(data, "adm:inv:rev:"):
		m.revokeAdminInvite(ctx, b, cb, admin, strings.TrimPrefix(data, "adm:inv:rev:"))
	case strings.HasPrefix(data, "adm:inv:"):
		m.showAdminInviteDetail(ctx, b, cb.chatID, cb.msgID, admin, strings.TrimPrefix(data, "adm:inv:"))
	}
}

func (m *Manager) showAdminInvites(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User) {
	invites, err := m.store.ListInvites(ctx, 12)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	rows := [][]models.InlineKeyboardButton{
		{
			btnPrimary(tr(admin.Language, "btn_inv_personal"), "adm:invnew:1:168"),
			btnDefault(tr(admin.Language, "btn_inv_group"), "adm:invnew:5:720"),
		},
		{
			btnDefault(tr(admin.Language, "btn_inv_unlimited"), "adm:invnew:0:720"),
		},
	}
	for i := range invites {
		inv := &invites[i]
		icon := "🟢"
		if !inv.IsUsable(now) {
			icon = "⚫"
		}
		name := inv.Label
		if name == "" {
			name = shortID(inv.Code)
		}
		usage := fmt.Sprintf("%d/∞", inv.UsedCount)
		if inv.MaxUses > 0 {
			usage = fmt.Sprintf("%d/%d", inv.UsedCount, inv.MaxUses)
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(fmt.Sprintf("%s %s · %s", icon, name, usage), "adm:inv:"+inv.ID),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmMenu)})
	title := tr(admin.Language, "invites_title", len(invites))
	if len(invites) == 0 {
		title += "\n" + tr(admin.Language, "invites_empty")
	}
	m.editOrSend(ctx, b, chatID, msgID, title, inlineKB(rows...))
}

func (m *Manager) createQuickInvite(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, spec string) {
	parts := strings.Split(spec, ":")
	maxUses, _ := strconv.Atoi(parts[0])
	expHours := 168
	if len(parts) > 1 {
		expHours, _ = strconv.Atoi(parts[1])
	}
	label := tr(admin.Language, "invite_label_personal")
	if maxUses == 5 {
		label = tr(admin.Language, "invite_label_group")
	} else if maxUses == 0 {
		label = tr(admin.Language, "invite_label_unlimited")
	}
	inv, err := m.fleet.CreateInvite(ctx, &fleet.CreateInviteInput{
		Label:          label,
		MaxUses:        maxUses,
		ExpiresInHours: expHours,
		ActorID:        admin.ID,
		Contour:        contourBot,
	})
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, "❌ "+esc(err.Error()), nil)
		return
	}
	cb.toast(ctx, b, tr(admin.Language, "toast_done"), false)
	m.showAdminInviteDetail(ctx, b, cb.chatID, cb.msgID, admin, inv.ID)
}

func (m *Manager) showAdminInviteDetail(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, inviteID string) {
	inv, err := m.store.GetInviteByID(ctx, inviteID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	status := "🟢 Active"
	if normalizeLang(admin.Language) == langRU {
		status = "🟢 Активен"
	}
	if !inv.IsUsable(now) {
		status = "⚫ Inactive"
		if normalizeLang(admin.Language) == langRU {
			status = "⚫ Неактивен"
		}
	}
	usage := fmt.Sprintf("%d / ∞", inv.UsedCount)
	if inv.MaxUses > 0 {
		usage = fmt.Sprintf("%d / %d", inv.UsedCount, inv.MaxUses)
	}
	expStr := tr(admin.Language, "never")
	if inv.ExpiresAt != nil {
		expStr = inv.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
	}

	st := m.Status()
	_, cfg := m.getActive()
	tgLink := ""
	if uname := strings.TrimPrefix(strings.TrimSpace(st.BotUsername), "@"); uname != "" {
		tgLink = fmt.Sprintf("https://t.me/%s?start=inv_%s", uname, inv.Code)
	}
	webLink := ""
	if cfg.PublicBaseURL != "" {
		webLink = cfg.PublicBaseURL + "/invite/" + inv.Code
	}

	var sb strings.Builder
	label := inv.Label
	if label == "" {
		label = shortID(inv.Code)
	}
	sb.WriteString(tr(admin.Language, "invite_card", esc(label), status, usage, esc(expStr)))
	if tgLink != "" {
		fmt.Fprintf(&sb, "\n\nTelegram: <code>%s</code>", esc(tgLink))
	}
	if webLink != "" {
		fmt.Fprintf(&sb, "\nWeb: <code>%s</code>", esc(webLink))
	}

	var rows [][]models.InlineKeyboardButton
	if tgLink != "" && canCopyText(tgLink) {
		rows = append(rows, []models.InlineKeyboardButton{btnCopy(tr(admin.Language, "btn_copy_tg_invite"), tgLink, stylePrimary)})
	}
	if webLink != "" && canCopyText(webLink) {
		rows = append(rows, []models.InlineKeyboardButton{btnCopy(tr(admin.Language, "btn_copy_web_invite"), webLink, "")})
	}
	if inv.RevokedAt == nil {
		rows = append(rows, []models.InlineKeyboardButton{btnDanger(tr(admin.Language, "btn_revoke"), "adm:inv:rev:"+inv.ID)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmInvites)})
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), inlineKB(rows...))
}

func (m *Manager) revokeAdminInvite(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, inviteID string) {
	if err := m.store.RevokeInvite(ctx, inviteID, time.Now().UTC()); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "revoke_invite", TargetID: inviteID,
	})
	cb.toast(ctx, b, tr(admin.Language, "toast_done"), false)
	m.showAdminInviteDetail(ctx, b, cb.chatID, cb.msgID, admin, inviteID)
}
