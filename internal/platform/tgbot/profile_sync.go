// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/platform/logger"
)

// DefaultBotCommands returns the minimal slash menu synced via setMyCommands
// per bot-identity § 5.2 (only /start and /lang; all navigation lives in ReplyKeyboard).
func DefaultBotCommands(lang string) []models.BotCommand {
	if normalizeLang(lang) == langRU {
		return []models.BotCommand{
			{Command: "start", Description: "Открыть меню и обновить клавиатуру"},
			{Command: "lang", Description: "Сменить язык (RU/EN)"},
		}
	}
	return []models.BotCommand{
		{Command: "start", Description: "Open menu and refresh keyboard"},
		{Command: "lang", Description: "Switch language (EN/RU)"},
	}
}

func (m *Manager) syncBotProfile(ctx context.Context, b *bot.Bot, cfg *RuntimeConfig) {
	if b == nil || ctx.Err() != nil {
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	// Sync minimal default command list for default/EN and RU locales.
	if _, err := b.SetMyCommands(syncCtx, &bot.SetMyCommandsParams{
		Commands: DefaultBotCommands(langEN),
		Scope:    &models.BotCommandScopeDefault{},
	}); err != nil {
		m.logWarn("setMyCommands default failed", logger.KeyError, RedactToken(err.Error(), cfg.Token))
	}
	if _, err := b.SetMyCommands(syncCtx, &bot.SetMyCommandsParams{
		Commands:     DefaultBotCommands(langRU),
		Scope:        &models.BotCommandScopeDefault{},
		LanguageCode: langRU,
	}); err != nil {
		m.logWarn("setMyCommands ru failed", logger.KeyError, RedactToken(err.Error(), cfg.Token))
	}

	// Purge legacy per-chat admin command menus so Telegram clients don't cache old slash commands.
	for _, chatID := range m.collectAdminChatIDs(syncCtx, cfg) {
		_, _ = b.DeleteMyCommands(syncCtx, &bot.DeleteMyCommandsParams{
			Scope: &models.BotCommandScopeChat{ChatID: chatID},
		})
	}
}
