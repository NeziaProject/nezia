// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) confirmRotateSubLink(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	kb := inlineKB([]models.InlineKeyboardButton{
		btnDanger(tr(user.Language, "btn_sub_confirm_rotate"), "cfg:subok:"+p.ID),
		btnDefault(tr(user.Language, "btn_cancel"), "cfg:show:"+p.ID),
	})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "config_sub_rotate_warn", esc(p.Name)), kb)
}

func (m *Manager) issueAndSendSubLink(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	subURL := m.buildSubURL(ctx, p.ID, user.ID)
	if subURL == "" {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	msg := tr(user.Language, "config_sub_issued", esc(p.Name), esc(subURL))
	rows := [][]models.InlineKeyboardButton{
		{btnURL(tr(user.Language, "btn_open_sub"), subURL, stylePrimary)},
	}
	if canCopyText(subURL) {
		rows[0] = append(rows[0], btnCopy(tr(user.Language, "btn_copy_sub"), subURL, ""))
	}
	if p.DeviceType == domain.DeviceRouter {
		amnisCmd := "amnis vpn add '" + subURL + "'"
		if canCopyText(amnisCmd) {
			rows = append(rows, []models.InlineKeyboardButton{
				btnCopy(tr(user.Language, "btn_copy_amnis"), amnisCmd, ""),
			})
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "cfg:show:"+p.ID)})
	m.sendHTML(ctx, b, chatID, msg, inlineKB(rows...))
}

func (m *Manager) sendPeerVPNURI(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok || p.VPNURI == "" {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	msg := tr(user.Language, "config_uri_msg", esc(p.Name), esc(p.VPNURI))
	if p.DeviceType == domain.DeviceRouter {
		msg += fmt.Sprintf("\n\n📡 <code>amnis vpn set '%s'</code>", esc(p.VPNURI))
	}
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "cfg:show:"+p.ID)})
	m.sendHTML(ctx, b, chatID, msg, kb)
}

func (m *Manager) rerenderStalePeer(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		return
	}
	if _, err := m.fleet.ReissuePeer(ctx, p.ID, vpn.MigrationRerender, user.ID, contourBot); err != nil {
		cb.toast(ctx, b, tr(user.Language, "err_generic"), true)
		return
	}
	cb.toast(ctx, b, tr(user.Language, "toast_updated"), false)
	m.showConfigDetail(ctx, b, cb.chatID, cb.msgID, user, isAdmin, p.ID)
}

func (m *Manager) showPeerRelayPicker(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		return
	}
	if user.TelegramID != nil {
		m.states.Set(*user.TelegramID, &userStep{Kind: stepNone, TargetID: p.ID})
	}
	relays, _ := m.store.ListRelays(ctx, p.NodeID)
	rows := [][]models.InlineKeyboardButton{
		{btnPrimary("Direct", "cfg:crel:direct")},
	}
	for i := range relays {
		r := &relays[i]
		if !r.Enabled {
			continue
		}
		lbl := r.Label
		if r.Region != "" {
			lbl += " (" + r.Region + ")"
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault("🛣 "+lbl, "cfg:crel:"+r.ID),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "cfg:show:"+p.ID)})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "config_pick_relay", esc(p.Name)), inlineKB(rows...))
}

func (m *Manager) sendPeerQRPhoto(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	payload := strings.TrimSpace(p.RawConf)
	if payload == "" || len(payload) > vpn.MaxSingleQRBytes {
		if vpn.FitsSingleQR(p.VPNURI) {
			payload = p.VPNURI
		}
	}
	if payload == "" {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "config_no_file"), nil)
		return
	}
	png, err := qrcode.Encode(payload, qrcode.Medium, 512)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	_, _ = b.SendPhoto(ctx, &bot.SendPhotoParams{
		ChatID:  chatID,
		Photo:   &models.InputFileUpload{Filename: "nezia-qr.png", Data: bytes.NewReader(png)},
		Caption: p.Name + " (" + strings.ToUpper(string(p.Protocol)) + ")",
	})
}

func (m *Manager) sendPeerConfDocument(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, peerID, relayID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok || p.RawConf == "" {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "config_no_file"), nil)
		return
	}
	conf := p.RawConf
	suffix := ""
	if relayID != "" && relayID != "direct" {
		if r, err := m.store.GetRelayByID(ctx, relayID); err == nil && r.Enabled && r.TargetNodeID == p.NodeID {
			conf = vpn.ApplyRelayToConf(conf, r.ListenHost, r.ListenPort)
			suffix = "-" + strings.ReplaceAll(strings.TrimSpace(r.Label), " ", "-")
		}
	}
	fname := "nezia-" + strings.ReplaceAll(strings.TrimSpace(p.Name), " ", "-") + suffix + ".conf"
	_, _ = b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   chatID,
		Document: &models.InputFileUpload{Filename: fname, Data: strings.NewReader(conf)},
		Caption:  p.Name,
	})
}

func (m *Manager) loadOwnedPeer(ctx context.Context, user *domain.User, isAdmin bool, peerID string) (*domain.Peer, bool) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, false
	}
	if !isAdmin {
		if p.UserID != user.ID {
			return nil, false
		}
		if p.Status == domain.PeerStatusDisabled || p.Status == domain.PeerStatusExpired {
			return nil, false
		}
		if p.ExpiresAt != nil && !p.ExpiresAt.After(time.Now().UTC()) {
			return nil, false
		}
	}
	return p, true
}

func (m *Manager) hasEnabledRelays(ctx context.Context, nodeID string) bool {
	relays, err := m.store.ListRelays(ctx, nodeID)
	if err != nil {
		return false
	}
	for i := range relays {
		if relays[i].Enabled {
			return true
		}
	}
	return false
}

func (m *Manager) buildSubURL(ctx context.Context, peerID, actorID string) string {
	_, cfg := m.getActive()
	if cfg.PublicBaseURL == "" {
		return ""
	}
	rawTok, _, err := m.delivery.IssueOrRotate(ctx, peerID, actorID, 168)
	if err != nil {
		return ""
	}
	return cfg.PublicBaseURL + "/sub/" + rawTok
}

func formatAmnisRouterSnippet(subURL, vpnURI, routedCIDRs string) (htmlBlock, copyCmd string) {
	switch {
	case subURL != "":
		copyCmd = fmt.Sprintf("amnis vpn add '%s'", subURL)
	case vpnURI != "":
		copyCmd = fmt.Sprintf("amnis vpn set '%s'", vpnURI)
	}
	var routes []string
	for cidr := range strings.SplitSeq(routedCIDRs, ",") {
		if c := strings.TrimSpace(cidr); c != "" {
			routes = append(routes, fmt.Sprintf("<code>amnis route add %s --comment \"nezia-s2s\"</code>", esc(c)))
		}
	}
	if len(routes) == 0 {
		return "", copyCmd
	}
	return "\n\n📡 <b>Amnis Router CLI:</b>\n" + strings.Join(routes, "\n"), copyCmd
}
