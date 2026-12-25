// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
)

func (m *Manager) startRequestFlow(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	if user.MaxConfigs != nil && *user.MaxConfigs > 0 {
		_, total, err := m.store.ListPeers(ctx, &store.PeerFilter{UserID: user.ID, Limit: 1})
		if err == nil && total >= *user.MaxConfigs {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "request_limit", *user.MaxConfigs), nil)
			return
		}
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_dev_standard"), CallbackData: "req:dev:standard"}},
		{{Text: tr(user.Language, "btn_dev_router"), CallbackData: "req:dev:router"}},
		{{Text: tr(user.Language, "btn_cancel"), CallbackData: "menu:cancel"}},
	}}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "request_pick_dev"), kb)
}

func (m *Manager) handleRequestCallback(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, data string) {
	switch {
	case data == "req:dev:standard" || data == "req:dev:router":
		dev := domain.DeviceStandard
		if strings.HasSuffix(data, ":router") {
			dev = domain.DeviceRouter
		}
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepRequestLabel, DeviceType: dev})
		}
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(user.Language, "btn_cancel"), CallbackData: "menu:cancel"}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "request_ask_label"), kb)
	case strings.HasPrefix(data, "req:approve:"):
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		m.startApproveRequest(ctx, b, chatID, user, strings.TrimPrefix(data, "req:approve:"))
	case strings.HasPrefix(data, "req:appnode:"):
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		rest := strings.TrimPrefix(data, "req:appnode:")
		if reqID, nodeID, ok := strings.Cut(rest, ":"); ok {
			m.approveRequestOnNode(ctx, b, chatID, user, reqID, nodeID)
		}
	case strings.HasPrefix(data, "req:reject:"):
		if !isAdmin {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "admin_denied"), nil)
			return
		}
		reqID := strings.TrimPrefix(data, "req:reject:")
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepRejectReason, TargetID: reqID})
		}
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(user.Language, "btn_cancel"), CallbackData: "menu:cancel"}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "req_ask_reason"), kb)
	}
}

func (m *Manager) submitVPNRequest(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, dev domain.DeviceType, rawLabel string) {
	label := strings.TrimSpace(rawLabel)
	if len(label) > 64 {
		label = label[:64]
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

func (m *Manager) startApproveRequest(ctx context.Context, b *bot.Bot, adminChatID int64, adminUser *domain.User, reqID string) {
	vr, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || vr.Status != domain.RequestPending {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	if vr.NodeID != "" {
		m.approveRequestOnNode(ctx, b, adminChatID, adminUser, reqID, vr.NodeID)
		return
	}
	nodes, _ := m.store.ListNodes(ctx)
	var choices []domain.Node
	for i := range nodes {
		if nodes[i].Role != domain.NodeRoleRelay && nodes[i].Status == domain.NodeStatusActive {
			choices = append(choices, nodes[i])
		}
	}
	if len(choices) <= 1 {
		nodeID := ""
		if len(choices) == 1 {
			nodeID = choices[0].ID
		}
		m.approveRequestOnNode(ctx, b, adminChatID, adminUser, reqID, nodeID)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(choices)+1)
	for i := range choices {
		n := &choices[i]
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         fmt.Sprintf("🟢 %s (%s)", n.Name, n.Role),
			CallbackData: "req:appnode:" + vr.ID + ":" + n.ID,
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(adminUser.Language, "btn_cancel"), CallbackData: "adm:reqs"}})
	prompt := fmt.Sprintf("Select node for <b>%s</b>:", esc(vr.Label))
	if normalizeLang(adminUser.Language) == langRU {
		prompt = fmt.Sprintf("Выберите ноду для заявки <b>%s</b>:", esc(vr.Label))
	}
	m.sendHTML(ctx, b, adminChatID, prompt, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) approveRequestOnNode(ctx context.Context, b *bot.Bot, adminChatID int64, adminUser *domain.User, reqID, nodeID string) {
	vr, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || vr.Status != domain.RequestPending {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	targetNodeID := strings.TrimSpace(nodeID)
	if targetNodeID == "" {
		targetNodeID = vr.NodeID
	}
	res, err := m.fleet.ProvisionPeer(ctx, &fleet.ProvisionInput{
		UserID:     vr.UserID,
		NodeID:     targetNodeID,
		Protocol:   vr.Protocol,
		Name:       vr.Label,
		DeviceType: vr.DeviceType,
		ActorID:    adminUser.ID,
		Contour:    contourBot,
	})
	if err != nil {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	vr.Status = domain.RequestApproved
	vr.PeerID = &res.Peer.ID
	vr.ProcessedBy = &adminUser.ID
	if err := m.store.UpdateRequest(ctx, vr); err != nil {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: adminUser.ID, Contour: contourBot, Action: "approve_request", TargetID: vr.ID,
	})
	m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "req_approved_admin", esc(res.Peer.Name)), nil)
	m.notifyRequestDecision(ctx, b, vr)
}

func (m *Manager) finalizeRejectRequest(ctx context.Context, b *bot.Bot, adminChatID int64, adminUser *domain.User, reqID, reason string) {
	vr, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || vr.Status != domain.RequestPending {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	clean := strings.TrimSpace(reason)
	if clean == "-" {
		clean = ""
	}
	vr.Status = domain.RequestRejected
	vr.Reason = clean
	vr.ProcessedBy = &adminUser.ID
	if err := m.store.UpdateRequest(ctx, vr); err != nil {
		m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: adminUser.ID, Contour: contourBot, Action: "reject_request", TargetID: vr.ID,
	})
	m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "req_rejected_admin"), nil)
	m.notifyRequestDecision(ctx, b, vr)
}

func (m *Manager) notifyRequestDecision(ctx context.Context, b *bot.Bot, vr *domain.VPNRequest) {
	u, err := m.store.GetUserByID(ctx, vr.UserID)
	if err != nil || u.TelegramID == nil || *u.TelegramID <= 0 {
		return
	}
	if vr.Status == domain.RequestApproved {
		m.sendHTML(ctx, b, *u.TelegramID, tr(u.Language, "request_approved", esc(vr.Label)), nil)
		if vr.PeerID != nil && *vr.PeerID != "" {
			m.showConfigDetail(ctx, b, *u.TelegramID, u, *vr.PeerID)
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
