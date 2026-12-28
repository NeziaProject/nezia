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
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	adminPeersPageSize = 8
	peerFilterAll      = "a"
	peerFilterOnline   = "o"
	peerFilterPaused   = "p"
	peerFilterInfra    = "i"
)

func (m *Manager) handleAdminPeerCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, data string) {
	switch {
	case data == cbAdmPeers:
		m.showAdminPeersPage(ctx, b, cb.chatID, cb.msgID, user, peerFilterAll, "", 0, "")
	case strings.HasPrefix(data, "adm:peers:"):
		m.handleAdminPeersPageCallback(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:peers:"))
	case data == "adm:peernew":
		m.startAdminCreatePeer(ctx, b, cb.chatID, cb.msgID, user)
	case strings.HasPrefix(data, "adm:peernew:"):
		m.handlePeerWizardCallback(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:peernew:"))
	case data == "adm:peersearch":
		m.startAdminPeerSearch(ctx, b, cb.chatID, cb.msgID, user)
	case strings.HasPrefix(data, "adm:peer:toggle:"):
		m.toggleAdminPeerStatus(ctx, b, cb, user, strings.TrimPrefix(data, "adm:peer:toggle:"))
	case strings.HasPrefix(data, "adm:peer:reissue:"):
		m.reissueAdminPeer(ctx, b, cb, user, strings.TrimPrefix(data, "adm:peer:reissue:"))
	case strings.HasPrefix(data, "adm:peer:rename:"):
		m.startRenameAdminPeer(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:peer:rename:"))
	case strings.HasPrefix(data, "adm:peer:role:"):
		m.cycleAdminPeerRole(ctx, b, cb, user, strings.TrimPrefix(data, "adm:peer:role:"))
	case strings.HasPrefix(data, "adm:peer:del:"):
		m.confirmDeleteAdminPeer(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:peer:del:"))
	case strings.HasPrefix(data, "adm:peer:delok:"):
		m.deleteAdminPeer(ctx, b, cb, user, strings.TrimPrefix(data, "adm:peer:delok:"))
	case strings.HasPrefix(data, "adm:peer:"):
		m.showAdminPeerDetail(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:peer:"))
	case strings.HasPrefix(data, "adm:xfer:"):
		m.startTransferPeer(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(data, "adm:xfer:"))
	case strings.HasPrefix(data, "adm:xferto:"):
		m.transferPeerToUserID(ctx, b, cb, user, strings.TrimPrefix(data, "adm:xferto:"))
	}
}

func (m *Manager) handleAdminPeersPageCallback(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, rest string) {
	parts := strings.Split(rest, ":")
	switch {
	case len(parts) == 1:
		page, _ := strconv.Atoi(parts[0])
		m.showAdminPeersPage(ctx, b, chatID, msgID, user, peerFilterAll, "", max(0, page), "")
	case len(parts) == 2:
		page, _ := strconv.Atoi(parts[1])
		m.showAdminPeersPage(ctx, b, chatID, msgID, user, parts[0], "", max(0, page), "")
	case len(parts) == 3 && parts[0] == "n":
		page, _ := strconv.Atoi(parts[2])
		m.showAdminPeersPage(ctx, b, chatID, msgID, user, peerFilterAll, parts[1], max(0, page), "")
	default:
		m.showAdminPeersPage(ctx, b, chatID, msgID, user, peerFilterAll, "", 0, "")
	}
}

func (m *Manager) showAdminPeersPage(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, filter, nodeID string, page int, query string) {
	allPeers, _, err := m.store.ListPeers(ctx, &store.PeerFilter{
		NodeID: nodeID,
		Query:  strings.TrimSpace(query),
		Limit:  500,
	})
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	filtered := filterPeerList(allPeers, filter, now)
	total := len(filtered)
	// Clamp page BEFORE multiplying by adminPeersPageSize to prevent integer overflow panic (M-33).
	maxPage := 0
	if total > 0 {
		maxPage = (total - 1) / adminPeersPageSize
	}
	page = min(max(page, 0), maxPage)
	start := page * adminPeersPageSize
	end := min(start+adminPeersPageSize, total)
	slice := filtered[start:end]

	rows := [][]models.InlineKeyboardButton{
		{
			btnPrimary(tr(user.Language, "btn_new_peer"), "adm:peernew"),
			btnDefault(tr(user.Language, "btn_search"), "adm:peersearch"),
		},
		{
			filterBtn(tr(user.Language, "btn_filter_all"), filter == peerFilterAll, "adm:peers:a:0"),
			filterBtn(tr(user.Language, "btn_filter_online"), filter == peerFilterOnline, "adm:peers:o:0"),
			filterBtn(tr(user.Language, "btn_filter_paused"), filter == peerFilterPaused, "adm:peers:p:0"),
			filterBtn(tr(user.Language, "btn_filter_infra"), filter == peerFilterInfra, "adm:peers:i:0"),
		},
	}
	for i := range slice {
		p := &slice[i]
		label := fmt.Sprintf("%s %s · %s", peerStatusIcon(p, now), p.Name, p.AllowedIPs)
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(label, "adm:peer:"+p.ID)})
	}
	if query == "" && total > adminPeersPageSize {
		var nav []models.InlineKeyboardButton
		cbPrefix := "adm:peers:" + filter + ":"
		if nodeID != "" {
			cbPrefix = "adm:peers:n:" + nodeID + ":"
		}
		if page > 0 {
			nav = append(nav, btnDefault(tr(user.Language, "btn_prev"), cbPrefix+strconv.Itoa(page-1)))
		}
		if end < total {
			nav = append(nav, btnDefault(tr(user.Language, "btn_next"), cbPrefix+strconv.Itoa(page+1)))
		}
		if len(nav) > 0 {
			rows = append(rows, nav)
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)})
	title := fmt.Sprintf("%s (%d)", tr(user.Language, "admin_peers_title"), total)
	if query != "" {
		title += fmt.Sprintf("\n🔎 <code>%s</code>", esc(query))
	}
	m.editOrSend(ctx, b, chatID, msgID, title, inlineKB(rows...))
}

func filterPeerList(all []domain.Peer, filter string, now time.Time) []domain.Peer {
	out := make([]domain.Peer, 0, len(all))
	for i := range all {
		p := &all[i]
		switch filter {
		case peerFilterOnline:
			if peerOnline(p, now) {
				out = append(out, *p)
			}
		case peerFilterPaused:
			if p.Status == domain.PeerStatusDisabled || p.Status == domain.PeerStatusExpired {
				out = append(out, *p)
			}
		case peerFilterInfra:
			if p.DeviceType == domain.DeviceInfra {
				out = append(out, *p)
			}
		default:
			out = append(out, *p)
		}
	}
	return out
}

func filterBtn(label string, active bool, cbData string) models.InlineKeyboardButton {
	if active {
		return btnPrimary("• "+label, cbData)
	}
	return btnDefault(label, cbData)
}

func (m *Manager) showAdminPeerDetail(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	owner := shortID(p.UserID)
	if u, uErr := m.store.GetUserByID(ctx, p.UserID); uErr == nil {
		owner = formatUserHandle(u)
	}
	nodeName := shortID(p.NodeID)
	if n, nErr := m.store.GetNodeByID(ctx, p.NodeID); nErr == nil {
		nodeName = n.Name
	}
	now := time.Now().UTC()
	var monthRx, monthTx int64
	if monthly, mErr := m.store.ListPeerMonthlyTraffic(ctx, now.Format("2006-01")); mErr == nil {
		if t, found := monthly[p.ID]; found {
			monthRx, monthTx = t.RxBytes, t.TxBytes
		}
	}
	msg := tr(user.Language, "admin_peer_card",
		peerStatusIcon(p, now), esc(p.Name), strings.ToUpper(string(p.Protocol)), string(p.DeviceType),
		owner, esc(nodeName), esc(p.InterfaceName), esc(p.AllowedIPs), string(p.Status),
		formatBytes(monthRx), formatBytes(monthTx), esc(formatRelativeTime(user.Language, p.LastHandshakeAt, now)),
	)

	toggleBtn := btnDefault(tr(user.Language, "btn_pause"), "adm:peer:toggle:"+p.ID)
	if p.Status == domain.PeerStatusDisabled {
		toggleBtn = btnSuccess(tr(user.Language, "btn_enable"), "adm:peer:toggle:"+p.ID)
	}
	rows := [][]models.InlineKeyboardButton{
		{btnPrimary(tr(user.Language, "btn_configs"), "cfg:show:"+p.ID)},
		{toggleBtn, btnDefault(tr(user.Language, "btn_rotate_keys"), "adm:peer:reissue:"+p.ID)},
		{
			btnDefault(tr(user.Language, "btn_rename"), "adm:peer:rename:"+p.ID),
			btnDefault(tr(user.Language, "btn_cycle_role"), "adm:peer:role:"+p.ID),
		},
		{
			btnDefault(tr(user.Language, "btn_transfer_peer"), "adm:xfer:"+p.ID),
			btnDanger(tr(user.Language, "btn_delete"), "adm:peer:del:"+p.ID),
		},
		{btnDefault(tr(user.Language, "btn_back"), cbAdmPeers)},
	}
	m.editOrSend(ctx, b, chatID, msgID, msg, inlineKB(rows...))
}

func (m *Manager) showClientApps(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	isRU := normalizeLang(user.Language) == langRU
	var sb strings.Builder
	sb.WriteString(tr(user.Language, "apps_title"))
	apps := vpn.RecommendedClientApps()
	for i := range apps {
		app := &apps[i]
		note := app.NoteEN
		if isRU {
			note = app.NoteRU
		}
		badge := ""
		if app.Recommended {
			badge = tr(user.Language, "apps_recommended")
		}
		fmt.Fprintf(&sb, "\n\n<b>%d. %s</b>%s\n%s", app.Priority, esc(app.Name), badge, esc(note))
		for _, l := range app.Links {
			fmt.Fprintf(&sb, "\n• <a href=\"%s\">%s</a>", esc(l.ResolvedURL(user.Language)), esc(l.ResolvedPlatform(user.Language)))
		}
	}
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "menu:main")})
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), kb)
}
