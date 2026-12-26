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
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) startAdminPeerSearch(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	if user.TelegramID == nil {
		return
	}
	m.states.Set(*user.TelegramID, &userStep{Kind: stepAdminPeerSearch})
	kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_search_prompt"), kb)
}

func (m *Manager) startAdminCreatePeer(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	nodes, err := m.store.ListNodes(ctx)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	var candidates []domain.Node
	for i := range nodes {
		if nodes[i].Role != domain.NodeRoleRelay {
			candidates = append(candidates, nodes[i])
		}
	}
	if len(candidates) == 0 {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "fleet_empty"), nil)
		return
	}
	if len(candidates) == 1 {
		m.selectPeerWizardNode(ctx, b, chatID, msgID, user, candidates[0].ID)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(candidates)+1)
	for i := range candidates {
		n := &candidates[i]
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(fmt.Sprintf("%s %s (%s)", nodeStatusIcon(n.Status), n.Name, n.Role), "adm:peernew:n:"+n.ID),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_pick_node"), inlineKB(rows...))
}

func (m *Manager) handlePeerWizardCallback(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, rest string) {
	if user.TelegramID == nil {
		return
	}
	switch {
	case strings.HasPrefix(rest, "n:"):
		m.selectPeerWizardNode(ctx, b, chatID, msgID, user, strings.TrimPrefix(rest, "n:"))
	case strings.HasPrefix(rest, "if:"):
		st, _ := m.states.Get(*user.TelegramID)
		st.InterfaceName = strings.TrimPrefix(rest, "if:")
		m.states.Set(*user.TelegramID, &st)
		m.askPeerWizardDevice(ctx, b, chatID, msgID, user)
	case strings.HasPrefix(rest, "dev:"):
		st, _ := m.states.Get(*user.TelegramID)
		st.DeviceType = domain.DeviceType(strings.TrimPrefix(rest, "dev:"))
		m.states.Set(*user.TelegramID, &st)
		m.askPeerWizardTunnel(ctx, b, chatID, msgID, user)
	case strings.HasPrefix(rest, "tun:"):
		st, _ := m.states.Get(*user.TelegramID)
		st.TunnelMode = strings.TrimPrefix(rest, "tun:")
		st.Kind = stepAdminCreatePeer
		m.states.Set(*user.TelegramID, &st)
		kb := inlineKB([]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)})
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_ask_name"), kb)
	default:
		m.selectPeerWizardNode(ctx, b, chatID, msgID, user, rest)
	}
}

func (m *Manager) selectPeerWizardNode(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, nodeID string) {
	if user.TelegramID == nil {
		return
	}
	st := &userStep{Kind: stepAdminCreatePeer, NodeID: nodeID, DeviceType: domain.DeviceStandard, TunnelMode: "full"}
	ifaces, _ := m.store.ListNodeInterfaces(ctx, nodeID)
	if len(ifaces) <= 1 {
		if len(ifaces) == 1 {
			st.InterfaceName = ifaces[0].Name
		}
		m.states.Set(*user.TelegramID, st)
		m.askPeerWizardDevice(ctx, b, chatID, msgID, user)
		return
	}
	m.states.Set(*user.TelegramID, st)
	nodeName := shortID(nodeID)
	if n, err := m.store.GetNodeByID(ctx, nodeID); err == nil {
		nodeName = n.Name
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(ifaces)+1)
	for i := range ifaces {
		f := &ifaces[i]
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(fmt.Sprintf("%s (%s :%d)", f.Name, strings.ToUpper(string(f.Protocol)), f.ListenPort), "adm:peernew:if:"+f.Name),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_pick_iface", esc(nodeName)), inlineKB(rows...))
}

func (m *Manager) askPeerWizardDevice(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	kb := inlineKB(
		[]models.InlineKeyboardButton{btnPrimary(tr(user.Language, "btn_dev_standard"), "adm:peernew:dev:standard")},
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_dev_router"), "adm:peernew:dev:router")},
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_dev_infra"), "adm:peernew:dev:infra")},
		[]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)},
	)
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_pick_dev"), kb)
}

func (m *Manager) askPeerWizardTunnel(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	kb := inlineKB(
		[]models.InlineKeyboardButton{btnPrimary(tr(user.Language, "btn_tunnel_full"), "adm:peernew:tun:full")},
		[]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_tunnel_split"), "adm:peernew:tun:split")},
		[]models.InlineKeyboardButton{btnDanger(tr(user.Language, "btn_cancel"), cbAdmPeers)},
	)
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "peer_pick_tunnel"), kb)
}

func (m *Manager) finalizeAdminCreatePeer(ctx context.Context, b *bot.Bot, chatID int64, admin *domain.User, st *userStep, rawName string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = "peer"
	}
	dev := st.DeviceType
	if dev == "" {
		dev = domain.DeviceStandard
	}
	res, err := m.fleet.ProvisionPeer(ctx, &fleet.ProvisionInput{
		UserID:        admin.ID,
		NodeID:        st.NodeID,
		InterfaceName: st.InterfaceName,
		Name:          name,
		DeviceType:    dev,
		TunnelMode:    st.TunnelMode,
		ActorID:       admin.ID,
		Contour:       contourBot,
	})
	if err != nil {
		m.sendHTML(ctx, b, chatID, "❌ "+esc(err.Error()), nil)
		return
	}
	if dev == domain.DeviceInfra && res.Peer.DeviceType != domain.DeviceInfra {
		res.Peer.DeviceType = domain.DeviceInfra
		_ = m.store.UpdatePeer(ctx, res.Peer)
	}
	m.showConfigDetail(ctx, b, chatID, 0, admin, true, res.Peer.ID)
}

func (m *Manager) toggleAdminPeerStatus(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if p.Status == domain.PeerStatusDisabled {
		p.Status = domain.PeerStatusActive
	} else {
		p.Status = domain.PeerStatusDisabled
	}
	if err = m.store.UpdatePeer(ctx, p); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_, _ = m.store.BumpNodeGeneration(ctx, p.NodeID)
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "toggle_peer_" + string(p.Status), TargetID: p.ID,
	})
	cb.toast(ctx, b, tr(admin.Language, "toast_updated"), false)
	m.showAdminPeerDetail(ctx, b, cb.chatID, cb.msgID, admin, p.ID)
}

func (m *Manager) reissueAdminPeer(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, peerID string) {
	res, err := m.fleet.ReissuePeer(ctx, peerID, vpn.MigrationRotateKeys, admin.ID, contourBot)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, "❌ "+esc(err.Error()), nil)
		return
	}
	cb.toast(ctx, b, tr(admin.Language, "toast_updated"), false)
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), "adm:peer:"+peerID)})
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "peer_rotated", esc(res.Peer.Name)), kb)
}

func (m *Manager) confirmDeleteAdminPeer(ctx context.Context, b *bot.Bot, chatID int64, msgID int, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	kb := inlineKB([]models.InlineKeyboardButton{
		btnDanger(tr(admin.Language, "btn_delete_confirm"), "adm:peer:delok:"+p.ID),
		btnDefault(tr(admin.Language, "btn_cancel"), "adm:peer:"+p.ID),
	})
	m.editOrSend(ctx, b, chatID, msgID, tr(admin.Language, "peer_del_confirm", esc(p.Name), esc(p.AllowedIPs)), kb)
}

func (m *Manager) deleteAdminPeer(ctx context.Context, b *bot.Bot, cb *cbCtx, admin *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	if err = m.store.DeletePeer(ctx, p.ID); err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "err_generic"), nil)
		return
	}
	_, _ = m.store.BumpNodeGeneration(ctx, p.NodeID)
	_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: admin.ID, Contour: contourBot, Action: "delete_peer", TargetID: p.ID,
	})
	cb.toast(ctx, b, tr(admin.Language, "toast_done"), false)
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(admin.Language, "btn_back"), cbAdmPeers)})
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(admin.Language, "peer_deleted", esc(p.Name)), kb)
}
