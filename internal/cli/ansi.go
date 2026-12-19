// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package cli implements Nezia 2.0's native ANSI lifecycle commands
// (bootstrap, uninstall, status, SHA-256 OTA update, and SSH TOFU enrolment).
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiGold   = "\033[38;5;214m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiRed    = "\033[31m"
)

// Printer writes structured, NO_COLOR-aware ANSI terminal output.
type Printer struct {
	w     io.Writer
	color bool
}

// NewPrinter constructs a Printer that enables ANSI colors only for interactive TTYs.
func NewPrinter(w io.Writer) *Printer {
	color := os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if f, ok := w.(*os.File); ok {
		if info, err := f.Stat(); err == nil {
			color = color && (info.Mode()&os.ModeCharDevice != 0)
		} else {
			color = false
		}
	} else {
		color = false
	}
	return &Printer{w: w, color: color}
}

func (p *Printer) paint(code, s string) string {
	if !p.color {
		return s
	}
	return code + s + ansiReset
}

// Banner prints the Nezia Obsidian & Gold section header.
func (p *Printer) Banner(title, subtitle string) {
	_, _ = fmt.Fprintf(p.w, "\n%s %s\n", p.paint(ansiBold+ansiGold, "◆ NEZIA 2.0"), p.paint(ansiBold, title))
	if subtitle != "" {
		_, _ = fmt.Fprintf(p.w, "  %s\n", p.paint(ansiDim, subtitle))
	}
	_, _ = fmt.Fprintln(p.w, p.paint(ansiDim, strings.Repeat("─", 56)))
}

// Step prints an in-progress action marker.
func (p *Printer) Step(format string, args ...any) {
	_, _ = fmt.Fprintf(p.w, "%s %s\n", p.paint(ansiGold, "==>"), fmt.Sprintf(format, args...))
}

// OK prints a green success line.
func (p *Printer) OK(format string, args ...any) {
	_, _ = fmt.Fprintf(p.w, "  %s %s\n", p.paint(ansiGreen, "✓"), fmt.Sprintf(format, args...))
}

// Warn prints a yellow warning line.
func (p *Printer) Warn(format string, args ...any) {
	_, _ = fmt.Fprintf(p.w, "  %s %s\n", p.paint(ansiYellow, "!"), fmt.Sprintf(format, args...))
}

// Err prints a red error line.
func (p *Printer) Err(format string, args ...any) {
	_, _ = fmt.Fprintf(p.w, "  %s %s\n", p.paint(ansiRed, "✗"), fmt.Sprintf(format, args...))
}

// KV prints a key-value summary row.
func (p *Printer) KV(key, val string) {
	_, _ = fmt.Fprintf(p.w, "  %s %s\n", p.paint(ansiDim, fmt.Sprintf("%-18s", key+":")), val)
}
