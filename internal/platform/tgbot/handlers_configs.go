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
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

func (m *Manager) showUserConfigs(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	peers, _, err := m.store.ListPeers(ctx, &store.PeerFilter{UserID: user.ID, Limit: 30})
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(peers)+1)
	for i := range peers {
		p := &peers[i]
		if p.Status == domain.PeerStatusDisabled || p.Status == domain.PeerStatusExpired {
			continue
		}
		label := fmt.Sprintf("🔐 %s (%s)", p.Name, strings.ToUpper(string(p.Protocol)))
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: "cfg:show:" + p.ID}})
	}
	if len(rows) == 0 {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "no_configs"), m.mainMenuMarkup(user.Language, false))
		return
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: "menu:main"}})
	m.sendHTML(ctx, b, chatID, tr(user.Language, "configs_title"), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) showConfigDetail(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil || p.UserID != user.ID {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	hs := tr(user.Language, "never")
	if p.LastHandshakeAt != nil {
		hs = p.LastHandshakeAt.Format("2006-01-02 15:04 UTC")
	}
	var monthRx, monthTx int64
	if monthly, mErr := m.store.ListPeerMonthlyTraffic(ctx, time.Now().UTC().Format("2006-01")); mErr == nil {
		if t, ok := monthly[p.ID]; ok {
			monthRx = t.RxBytes
			monthTx = t.TxBytes
		}
	}
	msg := tr(user.Language, "config_detail",
		esc(p.Name), strings.ToUpper(string(p.Protocol)), string(p.DeviceType),
		string(p.Status), formatBytes(monthRx), formatBytes(monthTx), hs,
	)
	var rows [][]models.InlineKeyboardButton
	subURL := m.buildSubURL(ctx, p.ID, user.ID)
	if subURL != "" {
		msg += tr(user.Language, "config_sub_link", esc(subURL))
		rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_open_sub"), URL: subURL}})
	}
	if p.VPNURI != "" {
		msg += tr(user.Language, "config_uri", esc(p.VPNURI))
		if vpn.HasIOSDoubleDash(p.VPNURI) {
			msg += tr(user.Language, "config_ios_warn")
		}
	}
	if p.DeviceType == domain.DeviceRouter {
		msg += formatAmnisRouterSnippet(subURL, p.VPNURI, p.RoutedCIDRs)
	}
	var actionRow []models.InlineKeyboardButton
	if p.RawConf != "" {
		actionRow = append(actionRow, models.InlineKeyboardButton{Text: tr(user.Language, "btn_download_conf"), CallbackData: "cfg:conf:" + p.ID})
	}
	if p.RawConf != "" || vpn.FitsSingleQR(p.VPNURI) {
		qrLbl := "📷 QR Code"
		if normalizeLang(user.Language) == langRU {
			qrLbl = "📷 QR-код"
		}
		actionRow = append(actionRow, models.InlineKeyboardButton{Text: qrLbl, CallbackData: "cfg:qr:" + p.ID})
	}
	if len(actionRow) > 0 {
		rows = append(rows, actionRow)
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{{Text: tr(user.Language, "btn_apps"), CallbackData: "menu:apps"}},
		[]models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: "menu:configs"}},
	)
	m.sendHTML(ctx, b, chatID, msg, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) sendPeerQRPhoto(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil || p.UserID != user.ID {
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

func formatAmnisRouterSnippet(subURL, vpnURI, routedCIDRs string) string {
	var sb strings.Builder
	sb.WriteString("\n\n📡 <b>Amnis Router CLI:</b>")
	if subURL != "" {
		fmt.Fprintf(&sb, "\n<code>amnis vpn add '%s'</code>", esc(subURL))
	} else if vpnURI != "" {
		fmt.Fprintf(&sb, "\n<code>amnis vpn set '%s'</code>", esc(vpnURI))
	}
	for cidr := range strings.SplitSeq(routedCIDRs, ",") {
		if c := strings.TrimSpace(cidr); c != "" {
			fmt.Fprintf(&sb, "\n<code>amnis route add %s --comment \"nezia-s2s\"</code>", esc(c))
		}
	}
	return sb.String()
}

func (m *Manager) sendPeerConfDocument(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, peerID string) {
	p, err := m.store.GetPeerByID(ctx, peerID)
	if err != nil || p.UserID != user.ID || p.RawConf == "" {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "config_no_file"), nil)
		return
	}
	fname := "nezia-" + strings.ReplaceAll(strings.TrimSpace(p.Name), " ", "-") + ".conf"
	_, _ = b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   chatID,
		Document: &models.InputFileUpload{Filename: fname, Data: strings.NewReader(p.RawConf)},
		Caption:  p.Name,
	})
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

func (m *Manager) sendHTML(ctx context.Context, b *bot.Bot, chatID int64, text string, markup models.ReplyMarkup) {
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,
	})
	if err != nil {
		_, cfg := m.getActive()
		m.logWarn("telegram sendMessage failed", "chat_id", chatID, logger.KeyError, RedactToken(err.Error(), cfg.Token))
	}
}

func (m *Manager) logInfo(msg string, args ...any) {
	if m.log != nil {
		m.log.Info(msg, args...)
	}
}

func (m *Manager) logWarn(msg string, args ...any) {
	if m.log != nil {
		m.log.Warn(msg, args...)
	}
}

func (m *Manager) sendMainMenu(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool) {
	m.sendHTML(ctx, b, chatID, tr(user.Language, "welcome"), m.mainMenuMarkup(user.Language, isAdmin))
}

func (m *Manager) toggleLanguage(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool) {
	if normalizeLang(user.Language) == langRU {
		user.Language = langEN
	} else {
		user.Language = langRU
	}
	_ = m.store.UpdateUser(ctx, user)
	m.sendHTML(ctx, b, chatID, tr(user.Language, "lang_switched"), m.mainMenuMarkup(user.Language, isAdmin))
}

func callbackChatID(cq *models.CallbackQuery) int64 {
	if cq.Message.Message != nil && cq.Message.Message.Chat.ID != 0 {
		return cq.Message.Message.Chat.ID
	}
	if cq.Message.InaccessibleMessage != nil && cq.Message.InaccessibleMessage.Chat.ID != 0 {
		return cq.Message.InaccessibleMessage.Chat.ID
	}
	return cq.From.ID
}
