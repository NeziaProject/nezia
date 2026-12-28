// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
)

func (m *Manager) startRequestFlow(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	if user.TelegramID != nil {
		if rem := m.states.CheckCooldown(*user.TelegramID, cooldownActionReq, antiSpamCooldown); rem > 0 {
			sec := max(1, int(math.Ceil(rem.Seconds())))
			m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "cooldown_wait", sec), nil)
			return
		}
	}
	if user.MaxConfigs != nil && *user.MaxConfigs > 0 {
		_, total, err := m.store.ListPeers(ctx, &store.PeerFilter{UserID: user.ID, Limit: 1})
		if err == nil && total >= *user.MaxConfigs {
			m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "request_limit", *user.MaxConfigs), nil)
			return
		}
	}
	kb := inlineKB(
		[]models.InlineKeyboardButton{btnPrimary(tr(user.Language, "btn_dev_standard"), "req:dev:standard")},
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_dev_router"), "req:dev:router")},
		[]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), "menu:cancel")},
	)
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "request_pick_dev"), kb)
}

func (m *Manager) handleRequestCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, isAdmin bool, data string) {
	switch {
	case data == "req:dev:standard" || data == "req:dev:router":
		dev := domain.DeviceStandard
		if strings.HasSuffix(data, ":router") {
			dev = domain.DeviceRouter
		}
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepRequestLabel, DeviceType: dev})
		}
		kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), "menu:cancel")})
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "request_ask_label"), kb)
	case strings.HasPrefix(data, "req:approve:"):
		if !isAdmin {
			cb.toast(ctx, b, tr(user.Language, "admin_denied"), true)
			return
		}
		m.startApproveRequest(ctx, b, cb, user, strings.TrimPrefix(data, "req:approve:"))
	case strings.HasPrefix(data, "req:appn:"):
		if !isAdmin || user.TelegramID == nil {
			cb.toast(ctx, b, tr(user.Language, "admin_denied"), true)
			return
		}
		st, ok := m.states.Get(*user.TelegramID)
		if !ok || st.TargetID == "" {
			cb.toast(ctx, b, tr(user.Language, "err_generic"), true)
			return
		}
		m.states.Clear(*user.TelegramID)
		m.approveRequestOnNode(ctx, b, cb, user, st.TargetID, strings.TrimPrefix(data, "req:appn:"))
	case strings.HasPrefix(data, "req:reject:"):
		if !isAdmin {
			cb.toast(ctx, b, tr(user.Language, "admin_denied"), true)
			return
		}
		reqID := strings.TrimPrefix(data, "req:reject:")
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepRejectReason, TargetID: reqID})
		}
		kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), "adm:reqs")})
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "req_ask_reason"), kb)
	}
}

func (m *Manager) submitVPNRequest(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, dev domain.DeviceType, rawLabel string) {
	label := strings.TrimSpace(rawLabel)
	if runes := []rune(label); len(runes) > 64 {
		label = string(runes[:64])
	}
	if label == "" {
		label = "device"
	}
	vr := &domain.VPNRequest{
		UserID:     user.ID,
		Protocol:   domain.ProtocolAWG,
		DeviceType: dev,
		Label:      label,
		Status:     domain.RequestPending,
	}
	if err := m.store.CreateRequest(ctx, vr); err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	if user.TelegramID != nil {
		m.states.MarkCooldown(*user.TelegramID, cooldownActionReq)
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "request_submitted", esc(label)), m.mainMenuMarkup(user.Language, m.isTelegramAdmin(ctx, chatID, user)))
	if m.bus != nil {
		m.bus.Publish(&plugins.Event{
			Type:     "request.created",
			ActorID:  user.ID,
			TargetID: vr.ID,
			Message:  fmt.Sprintf("%s (%s)", label, dev),
		})
	}
}

func (m *Manager) notifyRequestDecision(ctx context.Context, b *bot.Bot, vr *domain.VPNRequest) {
	u, err := m.store.GetUserByID(ctx, vr.UserID)
	if err != nil || u.TelegramID == nil || *u.TelegramID <= 0 {
		return
	}
	if vr.Status == domain.RequestApproved {
		m.sendHTML(ctx, b, *u.TelegramID, tr(u.Language, "request_approved", esc(vr.Label)), nil)
		if vr.PeerID != nil && *vr.PeerID != "" {
			if _, cfg := m.getActive(); cfg.PublicBaseURL != "" {
				if tok, tErr := m.store.GetActiveDeliveryTokenByPeer(ctx, *vr.PeerID); tErr != nil || tok == nil {
					m.issueAndSendSubLink(ctx, b, *u.TelegramID, u, false, *vr.PeerID)
				}
			}
			m.showConfigDetail(ctx, b, *u.TelegramID, 0, u, false, *vr.PeerID)
		}
		return
	}
	if vr.Status == domain.RequestRejected {
		suffix := ""
		if vr.Reason != "" {
			suffix = "\n" + esc(vr.Reason)
		}
		m.sendHTML(ctx, b, *u.TelegramID, tr(u.Language, "request_rejected", esc(vr.Label), suffix), nil)
	}
}
