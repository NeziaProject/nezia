// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (m *Manager) handleAdminRequestViewCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, data string) {
	if data == "adm:reqs" {
		m.showAdminRequests(ctx, b, cb.chatID, cb.msgID, admin)
		return
	}
	if strings.HasPrefix(data, "adm:req:") {
		m.showAdminRequestCard(ctx, b, cb.chatID, cb.msgID, admin, strings.TrimPrefix(data, "adm:req:"))
	}
}

func (m *Manager) showAdminRequests(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	reqs, err := m.store.ListRequests(ctx, domain.RequestPending, 15, 0)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	if len(reqs) == 0 {
		kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmInbox)})
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "reqs_empty"), kb)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(reqs)+1)
	for i := range reqs {
		r := &reqs[i]
		who := shortID(r.UserID)
		if owner, uErr := m.store.GetUserByID(ctx, r.UserID); uErr == nil {
			if owner.Username != "" {
				who = "@" + owner.Username
			} else if owner.FirstName != "" {
				who = owner.FirstName
			}
		}
		label := fmt.Sprintf("📥 %s · %s (%s)", shortSubject(r.Label, 18), who, r.DeviceType)
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(label, "adm:req:"+r.ID)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmInbox)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "reqs_title", len(reqs)), inlineKB(rows...))
}

func (m *Manager) showAdminRequestCard(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, reqID string) {
	r, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || r.Status != domain.RequestPending {
		m.showAdminRequests(ctx, b, chatID, msgID, admin)
		return
	}
	who := shortID(r.UserID)
	if owner, uErr := m.store.GetUserByID(ctx, r.UserID); uErr == nil {
		who = formatUserHandle(owner)
	}
	created := formatRelativeTime(admin.Language, &r.CreatedAt, time.Now().UTC())
	kb := inlineKB(
		[]models.InlineKeyboardButton{
			btnSuccess(tr(admin.Language, "btn_approve"), "req:approve:"+r.ID),
			btnDanger(tr(admin.Language, "btn_reject"), "req:reject:"+r.ID),
		},
		[]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), "adm:reqs")},
	)
	m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "req_card_admin", who, esc(r.Label), string(r.DeviceType), esc(created)), kb)
}

func (m *Manager) startApproveRequest(ctx context.Context, b *bot.Bot, cb *cbCtx, adminUser *domain.User, reqID string) {
	vr, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || vr.Status != domain.RequestPending {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	if vr.NodeID != "" {
		m.approveRequestOnNode(ctx, b, cb, adminUser, reqID, vr.NodeID)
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
		m.approveRequestOnNode(ctx, b, cb, adminUser, reqID, nodeID)
		return
	}
	if adminUser.TelegramID != nil {
		m.states.Set(*adminUser.TelegramID, &userStep{Kind: stepNone, TargetID: vr.ID})
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(choices)+1)
	for i := range choices {
		n := &choices[i]
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(fmt.Sprintf("🟢 %s (%s)", n.Name, n.Role), "req:appn:"+n.ID),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDanger(tr(adminUser.Language, "btn_cancel"), "adm:reqs")})
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "req_pick_node", esc(vr.Label)), inlineKB(rows...))
}

func (m *Manager) approveRequestOnNode(ctx context.Context, b *bot.Bot, cb *cbCtx, adminUser *domain.User, reqID, nodeID string) {
	vr, err := m.store.GetRequestByID(ctx, reqID)
	if err != nil || vr.Status != domain.RequestPending {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "err_generic"), nil)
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
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	vr.Status = domain.RequestApproved
	vr.PeerID = &res.Peer.ID
	vr.ProcessedBy = &adminUser.ID
	if err := m.store.UpdateRequest(ctx, vr); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "err_generic"), nil)
		return
	}
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: adminUser.ID, Contour: contourBot, Action: "approve_request", TargetID: vr.ID,
	})
	cb.toast(ctx, b, tr(adminUser.Language, "toast_done"), false)
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(adminUser.Language, "btn_back"), "adm:reqs")})
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(adminUser.Language, "req_approved_admin", esc(res.Peer.Name)), kb)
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
	m.sendHTML(ctx, b, adminChatID, tr(adminUser.Language, "req_rejected_admin"), inlineKB(
		[]models.InlineKeyboardButton{btnDefault(tr(adminUser.Language, "btn_back"), "adm:reqs")},
	))
	m.notifyRequestDecision(ctx, b, vr)
}
