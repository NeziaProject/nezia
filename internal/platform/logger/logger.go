// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

type ctxKey string

const correlationCtxKey ctxKey = "nezia_correlation_id"

// New creates a logfmt slog.Logger writing to w (defaults to os.Stderr).
func New(w io.Writer, level, component string) *slog.Logger {
	if w == nil {
		w = os.Stderr
	}
	opts := &slog.HandlerOptions{Level: parseLevel(level)}
	base := slog.New(slog.NewTextHandler(w, opts))
	if strings.TrimSpace(component) != "" {
		base = base.With(KeyComponent, strings.TrimSpace(component))
	}
	return base
}

// WithCorrelation stores a sanitized correlation ID in ctx.
func WithCorrelation(ctx context.Context, id string) context.Context {
	clean := strings.TrimSpace(id)
	if clean == "" {
		return ctx
	}
	return context.WithValue(ctx, correlationCtxKey, clean)
}

// CorrelationFrom extracts the correlation ID from ctx, if present.
func CorrelationFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(correlationCtxKey).(string); ok {
		return v
	}
	return ""
}

// FromContext enriches log with correlation_id when present in ctx.
func FromContext(ctx context.Context, log *slog.Logger) *slog.Logger {
	if log == nil {
		log = New(os.Stderr, "info", "nezia")
	}
	if cid := CorrelationFrom(ctx); cid != "" {
		return log.With(KeyCorrelationID, cid)
	}
	return log
}

func parseLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
