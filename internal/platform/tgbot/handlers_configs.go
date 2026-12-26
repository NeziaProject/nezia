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
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) handleConfigCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, isAdmin bool, data string) {
	switch {
	case strings.HasPrefix(data, "cfg:show:"):
		m.showConfigDetail(ctx, b, cb.chatID, cb.msgID, user, isAdmin, strings.TrimPrefix(data, "cfg:show:"))
	case strings.HasPrefix(data, "cfg:uri:"):
		m.sendPeerVPNURI(ctx, b, cb.chatID, user, isAdmin, strings.TrimPrefix(data, "cfg:uri:"))
		cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	case strings.HasPrefix(data, "cfg:conf:"):
		m.sendPeerConfDocument(ctx, b, cb.chatID, user, isAdmin, strings.TrimPrefix(data, "cfg:conf:"), "")
		cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	case strings.HasPrefix(data, "cfg:relays:"):
		m.showPeerRelayPicker(ctx, b, cb.chatID, cb.msgID, user, isAdmin, strings.TrimPrefix(data, "cfg:relays:"))
	case strings.HasPrefix(data, "cfg:crel:"):
		if user.TelegramID != nil {
			if st, ok := m.states.Get(*user.TelegramID); ok && st.TargetID != "" {
				m.sendPeerConfDocument(ctx, b, cb.chatID, user, isAdmin, st.TargetID, strings.TrimPrefix(data, "cfg:crel:"))
				cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
			}
		}
	case strings.HasPrefix(data, "cfg:qr:"):
		m.sendPeerQRPhoto(ctx, b, cb.chatID, user, isAdmin, strings.TrimPrefix(data, "cfg:qr:"))
		cb.toast(ctx, b, tr(user.Language, "toast_done"), false)
	case strings.HasPrefix(data, "cfg:subwarn:"):
		m.confirmRotateSubLink(ctx, b, cb.chatID, cb.msgID, user, isAdmin, strings.TrimPrefix(data, "cfg:subwarn:"))
	case strings.HasPrefix(data, "cfg:subok:"):
		m.issueAndSendSubLink(ctx, b, cb.chatID, user, isAdmin, strings.TrimPrefix(data, "cfg:subok:"))
		cb.toast(ctx, b, tr(user.Language, "toast_updated"), false)
	case strings.HasPrefix(data, "cfg:stale:"):
		m.rerenderStalePeer(ctx, b, cb, user, isAdmin, strings.TrimPrefix(data, "cfg:stale:"))
	}
}

func (m *Manager) showUserConfigs(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool) {
	peers, _, err := m.store.ListPeers(ctx, &store.PeerFilter{UserID: user.ID, Limit: 30})
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	rows := make([][]models.InlineKeyboardButton, 0, len(peers)+1)
	for i := range peers {
		p := &peers[i]
		if p.Status == domain.PeerStatusDisabled || p.Status == domain.PeerStatusExpired {
			continue
		}
		label := fmt.Sprintf("%s %s (%s)", peerStatusIcon(p, now), p.Name, strings.ToUpper(string(p.Protocol)))
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(label, "cfg:show:"+p.ID)})
	}
	if len(rows) == 0 {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "no_configs"), m.mainMenuMarkup(user.Language, isAdmin))
		return
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "menu:main")})
	m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "configs_title"), inlineKB(rows...))
}

func (m *Manager) showConfigDetail(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, isAdmin bool, peerID string) {
	p, ok := m.loadOwnedPeer(ctx, user, isAdmin, peerID)
	if !ok {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	hs := formatRelativeTime(user.Language, p.LastHandshakeAt, now)
	var monthRx, monthTx int64
	if monthly, mErr := m.store.ListPeerMonthlyTraffic(ctx, now.Format("2006-01")); mErr == nil {
		if t, found := monthly[p.ID]; found {
			monthRx, monthTx = t.RxBytes, t.TxBytes
		}
	}
	msg := tr(user.Language, "config_detail",
		esc(p.Name), strings.ToUpper(string(p.Protocol)), string(p.DeviceType),
		peerStatusIcon(p, now), string(p.Status), formatBytes(monthRx), formatBytes(monthTx), esc(hs),
	)

	var rows [][]models.InlineKeyboardButton
	if p.VPNURI != "" {
		if canCopyText(p.VPNURI) {
			rows = append(rows, []models.InlineKeyboardButton{
				btnCopy(tr(user.Language, "btn_copy_vpn"), p.VPNURI, stylePrimary),
			})
		} else {
			rows = append(rows, []models.InlineKeyboardButton{
				btnPrimary(tr(user.Language, "btn_show_vpn"), "cfg:uri:"+p.ID),
			})
		}
		if vpn.HasIOSDoubleDash(p.VPNURI) {
			msg += tr(user.Language, "config_ios_warn")
		}
	}

	var fileRow []models.InlineKeyboardButton
	if p.RawConf != "" {
		fileRow = append(fileRow, btnDefault(tr(user.Language, "btn_download_conf"), "cfg:conf:"+p.ID))
	}
	if p.RawConf != "" || vpn.FitsSingleQR(p.VPNURI) {
		fileRow = append(fileRow, btnDefault(tr(user.Language, "btn_qr_code"), "cfg:qr:"+p.ID))
	}
	if len(fileRow) > 0 {
		rows = append(rows, fileRow)
	}

	if p.RawConf != "" && m.hasEnabledRelays(ctx, p.NodeID) {
		rows = append(rows, []models.InlineKeyboardButton{
			btnDefault(tr(user.Language, "btn_relay_route"), "cfg:relays:"+p.ID),
		})
	}

	// Never auto-rotate /sub tokens on view (protects active Amnis Router subscriptions).
	_, cfg := m.getActive()
	if cfg.PublicBaseURL != "" {
		activeTok, tokErr := m.store.GetActiveDeliveryTokenByPeer(ctx, p.ID)
		if tokErr == nil && activeTok != nil {
			msg += tr(user.Language, "config_sub_active")
			rows = append(rows, []models.InlineKeyboardButton{
				btnDefault(tr(user.Language, "btn_sub_rotate"), "cfg:subwarn:"+p.ID),
			})
		} else {
			msg += tr(user.Language, "config_sub_none")
			rows = append(rows, []models.InlineKeyboardButton{
				btnDefault(tr(user.Language, "btn_sub_issue"), "cfg:subok:"+p.ID),
			})
		}
	}

	if node, nErr := m.store.GetNodeByID(ctx, p.NodeID); nErr == nil && vpn.IsPeerConfigStale(p, node) {
		msg += tr(user.Language, "config_stale_warn")
		rows = append(rows, []models.InlineKeyboardButton{
			btnSuccess(tr(user.Language, "btn_rerender_stale"), "cfg:stale:"+p.ID),
		})
	}

	if p.DeviceType == domain.DeviceRouter {
		snippet, cliCmd := formatAmnisRouterSnippet("", p.VPNURI, p.RoutedCIDRs)
		msg += snippet
		if canCopyText(cliCmd) {
			rows = append(rows, []models.InlineKeyboardButton{
				btnCopy(tr(user.Language, "btn_copy_amnis"), cliCmd, ""),
			})
		}
	}

	rows = append(rows, []models.InlineKeyboardButton{
		btnDefault(tr(user.Language, "btn_apps"), "menu:apps"),
		btnDefault(tr(user.Language, "btn_back"), "menu:configs"),
	})
	m.editOrSend(ctx, b, chatID, msgID, msg, inlineKB(rows...))
}
