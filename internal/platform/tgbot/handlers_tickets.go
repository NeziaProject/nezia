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
	"github.com/NeziaProject/nezia/internal/core/plugins"
)

func (m *Manager) showUserTickets(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	tickets, err := m.store.ListTickets(ctx, user.ID, "", 15, 0)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(tickets)+2)
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: tr(user.Language, "btn_new_ticket"), CallbackData: "tk:new"},
	})
	for i := range tickets {
		tk := &tickets[i]
		icon := "🟢"
		if tk.Status == domain.TicketClosed {
			icon = "🔒"
		}
		label := fmt.Sprintf("%s %s (%s)", icon, shortSubject(tk.Subject, 28), tk.Category)
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: label, CallbackData: "tk:view:" + tk.ID},
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: tr(user.Language, "btn_back"), CallbackData: "menu:main"},
	})
	title := tr(user.Language, "tickets_title")
	if len(tickets) == 0 {
		title += "\n" + tr(user.Language, "tickets_empty")
	}
	m.sendHTML(ctx, b, chatID, title, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) handleTicketCallback(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, data string) {
	switch {
	case data == "tk:new":
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: "🔌 Connection", CallbackData: "tk:cat:connection"},
				{Text: "📡 Router / Amnis", CallbackData: "tk:cat:router"},
			},
			{{Text: "💬 General", CallbackData: "tk:cat:general"}},
			{{Text: tr(user.Language, "btn_cancel"), CallbackData: "menu:cancel"}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_ask_cat"), kb)
	case strings.HasPrefix(data, "tk:cat:"):
		cat := strings.TrimPrefix(data, "tk:cat:")
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepTicketText, Category: cat})
		}
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(user.Language, "btn_cancel"), CallbackData: "menu:cancel"}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_ask_text"), kb)
	case strings.HasPrefix(data, "tk:view:"):
		m.showTicketThread(ctx, b, chatID, user, isAdmin, strings.TrimPrefix(data, "tk:view:"))
	case strings.HasPrefix(data, "tk:reply:"):
		tkID := strings.TrimPrefix(data, "tk:reply:")
		if user.TelegramID != nil {
			m.states.Set(*user.TelegramID, &userStep{Kind: stepTicketReply, TargetID: tkID})
		}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_ask_reply", shortID(tkID)), nil)
	case strings.HasPrefix(data, "tk:close:"):
		m.closeTicket(ctx, b, chatID, user, isAdmin, strings.TrimPrefix(data, "tk:close:"))
	}
}

func (m *Manager) submitNewTicket(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, category, body string) {
	text := strings.TrimSpace(body)
	if text == "" {
		return
	}
	tk := &domain.Ticket{
		UserID:   user.ID,
		Category: category,
		Subject:  shortSubject(text, 64),
		Status:   domain.TicketOpen,
	}
	first := &domain.TicketMessage{Sender: "user", Body: text}
	if err := m.store.CreateTicket(ctx, tk, first); err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_created", shortID(tk.ID)), m.mainMenuMarkup(user.Language, m.isTelegramAdmin(ctx, chatID, user)))
	if m.bus != nil {
		m.bus.Publish(&plugins.Event{
			Type:     "ticket.created",
			ActorID:  user.ID,
			TargetID: tk.ID,
			Message:  tk.Subject,
		})
	}
}

func (m *Manager) showTicketThread(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, tkID string) {
	tk, err := m.store.GetTicketByID(ctx, tkID)
	if err != nil || (!isAdmin && tk.UserID != user.ID) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>#%s</b> [%s · %s]\n%s\n", shortID(tk.ID), esc(tk.Category), string(tk.Status), esc(tk.Subject))
	for _, msg := range tk.Messages {
		prefix := "👤"
		if msg.Sender == "admin" {
			prefix = "🛡"
		}
		fmt.Fprintf(&sb, "\n%s %s", prefix, esc(msg.Body))
	}
	var rows [][]models.InlineKeyboardButton
	if tk.Status == domain.TicketOpen {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: tr(user.Language, "btn_reply"), CallbackData: "tk:reply:" + tk.ID},
			{Text: tr(user.Language, "btn_close_ticket"), CallbackData: "tk:close:" + tk.ID},
		})
	}
	back := "menu:support"
	if isAdmin && tk.UserID != user.ID {
		back = "adm:tickets"
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: back}})
	m.sendHTML(ctx, b, chatID, sb.String(), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) submitTicketReply(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, tkID, body string) {
	tk, err := m.store.GetTicketByID(ctx, tkID)
	if err != nil || (!isAdmin && tk.UserID != user.ID) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	sender := "user"
	if isAdmin && tk.UserID != user.ID {
		sender = "admin"
	}
	msg := &domain.TicketMessage{TicketID: tk.ID, Sender: sender, Body: strings.TrimSpace(body)}
	if err := m.store.AddTicketMessage(ctx, msg); err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_reply_sent"), nil)
	if sender == "admin" {
		m.notifyTicketReplyToUser(ctx, b, tk.ID, msg.Body)
	} else if m.bus != nil {
		m.bus.Publish(&plugins.Event{
			Type:     "ticket.user_reply",
			ActorID:  user.ID,
			TargetID: tk.ID,
			Message:  msg.Body,
		})
	}
}

func (m *Manager) closeTicket(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, isAdmin bool, tkID string) {
	tk, err := m.store.GetTicketByID(ctx, tkID)
	if err != nil || (!isAdmin && tk.UserID != user.ID) {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	if err := m.store.UpdateTicketStatus(ctx, tk.ID, domain.TicketClosed); err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	m.sendHTML(ctx, b, chatID, tr(user.Language, "ticket_closed", shortID(tk.ID)), nil)
}

func (m *Manager) notifyTicketReplyToUser(ctx context.Context, b *bot.Bot, tkID, body string) {
	tk, err := m.store.GetTicketByID(ctx, tkID)
	if err != nil {
		return
	}
	u, err := m.store.GetUserByID(ctx, tk.UserID)
	if err != nil || u.TelegramID == nil || *u.TelegramID <= 0 {
		return
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(u.Language, "btn_reply"), CallbackData: "tk:reply:" + tk.ID}},
	}}
	m.sendHTML(ctx, b, *u.TelegramID, tr(u.Language, "ticket_replied", shortID(tk.ID), esc(body)), kb)
}

func shortSubject(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen-1]) + "…"
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
