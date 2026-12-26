// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/platform/logger"
)

// Telegram Bot API 9.4 button semantic styles (bot-identity § 5.5).
const (
	stylePrimary = "primary"
	styleSuccess = "success"
	styleDanger  = "danger"
)

const (
	maxCallbackDataBytes = 64
	maxCopyTextRunes     = 256
)

func canCopyText(s string) bool {
	n := len([]rune(s))
	return n >= 1 && n <= maxCopyTextRunes
}

type cbCtx struct {
	id       string
	chatID   int64
	msgID    int
	answered bool
}

func newCBCtx(cq *models.CallbackQuery) *cbCtx {
	return &cbCtx{
		id:     cq.ID,
		chatID: callbackChatID(cq),
		msgID:  callbackMsgID(cq),
	}
}

func (c *cbCtx) toast(ctx context.Context, b *bot.Bot, text string, alert bool) {
	if c == nil || c.id == "" || c.answered || b == nil {
		return
	}
	c.answered = true
	_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
		CallbackQueryID: c.id,
		Text:            text,
		ShowAlert:       alert,
	})
}

func (c *cbCtx) ack(ctx context.Context, b *bot.Bot) {
	c.toast(ctx, b, "", false)
}

func btnDefault(text, data string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, CallbackData: data}
}

func btnPrimary(text, data string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, CallbackData: data, Style: stylePrimary}
}

func btnSuccess(text, data string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, CallbackData: data, Style: styleSuccess}
}

func btnDanger(text, data string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, CallbackData: data, Style: styleDanger}
}

func btnURL(text, url, style string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, URL: url, Style: style}
}

func btnCopy(text, copyText, style string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{
		Text:     text,
		CopyText: &models.CopyTextButton{Text: copyText},
		Style:    style,
	}
}

func kbBtn(text string) models.KeyboardButton {
	return models.KeyboardButton{Text: text}
}

func kbBtnPrimary(text string) models.KeyboardButton {
	return models.KeyboardButton{Text: text, Style: stylePrimary}
}

func inlineKB(rows ...[]models.InlineKeyboardButton) *models.InlineKeyboardMarkup {
	clean := make([][]models.InlineKeyboardButton, 0, len(rows))
	for _, r := range rows {
		if len(r) > 0 {
			clean = append(clean, r)
		}
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: clean}
}

func (m *Manager) editOrSend(ctx context.Context, b *bot.Bot, chatID int64, msgID int, text string, markup *models.InlineKeyboardMarkup) {
	if msgID > 0 {
		_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:      chatID,
			MessageID:   msgID,
			Text:        text,
			ParseMode:   models.ParseModeHTML,
			ReplyMarkup: markup,
		})
		if err == nil {
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
			return
		}
	}
	var rm models.ReplyMarkup
	if markup != nil {
		rm = markup
	}
	m.sendHTML(ctx, b, chatID, text, rm)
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

func callbackChatID(cq *models.CallbackQuery) int64 {
	if cq.Message.Message != nil && cq.Message.Message.Chat.ID != 0 {
		return cq.Message.Message.Chat.ID
	}
	if cq.Message.InaccessibleMessage != nil && cq.Message.InaccessibleMessage.Chat.ID != 0 {
		return cq.Message.InaccessibleMessage.Chat.ID
	}
	return cq.From.ID
}

func callbackMsgID(cq *models.CallbackQuery) int {
	if cq.Message.Message != nil {
		return cq.Message.Message.ID
	}
	return 0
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

func waitStop(cancel context.CancelFunc, done chan struct{}) {
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}
