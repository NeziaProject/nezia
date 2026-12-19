// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CreateTicket atomically creates a support ticket and its initial message.
func (d *DB) CreateTicket(ctx context.Context, t *domain.Ticket, firstMsg *domain.TicketMessage) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.Status == "" {
		t.Status = domain.TicketOpen
	}
	if t.Category == "" {
		t.Category = "general"
	}

	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO tickets (id, user_id, category, subject, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			t.ID, t.UserID, t.Category, t.Subject, string(t.Status),
			formatTime(t.CreatedAt), formatTime(t.UpdatedAt),
		); err != nil {
			return mapSQLiteErr(err)
		}
		if firstMsg != nil {
			if firstMsg.ID == "" {
				firstMsg.ID = uuid.NewString()
			}
			firstMsg.TicketID = t.ID
			if firstMsg.CreatedAt.IsZero() {
				firstMsg.CreatedAt = now
			}
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO ticket_messages (id, ticket_id, sender, body, created_at)
				VALUES (?, ?, ?, ?, ?)`,
				firstMsg.ID, firstMsg.TicketID, firstMsg.Sender, firstMsg.Body, formatTime(firstMsg.CreatedAt),
			); err != nil {
				return mapSQLiteErr(err)
			}
		}
		return nil
	})
}

// GetTicketByID fetches a ticket along with its full ordered message thread.
func (d *DB) GetTicketByID(ctx context.Context, id string) (*domain.Ticket, error) {
	row := d.reader.QueryRowContext(ctx,
		"SELECT id, user_id, category, subject, status, created_at, updated_at FROM tickets WHERE id = ?", id)
	var (
		t                        domain.Ticket
		status, created, updated string
	)
	if err := row.Scan(&t.ID, &t.UserID, &t.Category, &t.Subject, &status, &created, &updated); err != nil {
		return nil, mapSQLiteErr(err)
	}
	t.Status = domain.TicketStatus(status)
	t.CreatedAt = parseTime(created)
	t.UpdatedAt = parseTime(updated)

	rows, err := d.reader.QueryContext(ctx,
		"SELECT id, ticket_id, sender, body, created_at FROM ticket_messages WHERE ticket_id = ? ORDER BY created_at ASC", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			m  domain.TicketMessage
			cr string
		)
		if err := rows.Scan(&m.ID, &m.TicketID, &m.Sender, &m.Body, &cr); err != nil {
			return nil, err
		}
		m.CreatedAt = parseTime(cr)
		t.Messages = append(t.Messages, m)
	}
	return &t, rows.Err()
}

// ListTickets lists tickets filtered by optional userID and status.
func (d *DB) ListTickets(ctx context.Context, userID string, status domain.TicketStatus, limit, offset int) ([]domain.Ticket, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := "SELECT id, user_id, category, subject, status, created_at, updated_at FROM tickets WHERE 1=1"
	var args []any
	if userID != "" {
		query += " AND user_id = ?"
		args = append(args, userID)
	}
	if status != "" {
		query += " AND status = ?"
		args = append(args, string(status))
	}
	query += " ORDER BY updated_at DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := d.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Ticket, 0, limit)
	for rows.Next() {
		var (
			t                    domain.Ticket
			st, created, updated string
		)
		if err := rows.Scan(&t.ID, &t.UserID, &t.Category, &t.Subject, &st, &created, &updated); err != nil {
			return nil, err
		}
		t.Status = domain.TicketStatus(st)
		t.CreatedAt = parseTime(created)
		t.UpdatedAt = parseTime(updated)
		out = append(out, t)
	}
	return out, rows.Err()
}

// AddTicketMessage appends a reply to a ticket and bumps its updated_at timestamp.
func (d *DB) AddTicketMessage(ctx context.Context, msg *domain.TicketMessage) error {
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	return d.withWriteTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx,
			"INSERT INTO ticket_messages (id, ticket_id, sender, body, created_at) VALUES (?, ?, ?, ?, ?)",
			msg.ID, msg.TicketID, msg.Sender, msg.Body, formatTime(msg.CreatedAt),
		); err != nil {
			return mapSQLiteErr(err)
		}
		_, err := conn.ExecContext(ctx, "UPDATE tickets SET updated_at = ? WHERE id = ?", formatTime(msg.CreatedAt), msg.TicketID)
		return err
	})
}

// UpdateTicketStatus opens or closes a ticket.
func (d *DB) UpdateTicketStatus(ctx context.Context, id string, status domain.TicketStatus) error {
	res, err := d.writer.ExecContext(ctx,
		"UPDATE tickets SET status = ?, updated_at = ? WHERE id = ?",
		string(status), formatTime(time.Now().UTC()), id,
	)
	if err != nil {
		return err
	}
	return checkRowsAffected(res)
}
