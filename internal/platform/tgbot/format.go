// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const onlineHandshakeWindow = 3 * time.Minute

func esc(s string) string {
	return html.EscapeString(s)
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), suffixes[exp])
}

func formatRelativeTime(lang string, t *time.Time, now time.Time) string {
	if t == nil || t.IsZero() {
		return tr(lang, "never")
	}
	d := now.Sub(*t)
	if d < 0 {
		d = 0
	}
	isRU := normalizeLang(lang) == langRU
	switch {
	case d < time.Minute:
		return tr(lang, "time_just_now")
	case d < time.Hour:
		mins := int(d / time.Minute)
		return tr(lang, "time_mins_ago", mins)
	case d < 24*time.Hour:
		hours := int(d / time.Hour)
		return tr(lang, "time_hours_ago", hours)
	}
	msk := time.FixedZone("MSK", 3*3600)
	local := t.In(msk)
	nowLocal := now.In(msk)
	if isRU {
		if local.YearDay() == nowLocal.YearDay() && local.Year() == nowLocal.Year() {
			return tr(lang, "time_today", local.Format("15:04"))
		}
		yest := nowLocal.AddDate(0, 0, -1)
		if local.YearDay() == yest.YearDay() && local.Year() == yest.Year() {
			return tr(lang, "time_yesterday", local.Format("15:04"))
		}
		return local.Format("02.01 15:04")
	}
	utc := t.UTC()
	nowUTC := now.UTC()
	if utc.YearDay() == nowUTC.YearDay() && utc.Year() == nowUTC.Year() {
		return tr(lang, "time_today", utc.Format("15:04"))
	}
	yest := nowUTC.AddDate(0, 0, -1)
	if utc.YearDay() == yest.YearDay() && utc.Year() == yest.Year() {
		return tr(lang, "time_yesterday", utc.Format("15:04"))
	}
	return utc.Format("Jan 02 15:04")
}

func peerOnline(p *domain.Peer, now time.Time) bool {
	if p == nil || p.LastHandshakeAt == nil || p.Status != domain.PeerStatusActive {
		return false
	}
	return now.Sub(*p.LastHandshakeAt) <= onlineHandshakeWindow
}

func peerStatusIcon(p *domain.Peer, now time.Time) string {
	if p == nil {
		return "⚪"
	}
	switch p.Status {
	case domain.PeerStatusDisabled, domain.PeerStatusExpired:
		return "⏸"
	case domain.PeerStatusProvisioning:
		return "🟡"
	default:
		if peerOnline(p, now) {
			return "🟢"
		}
		return "⚪"
	}
}

func formatUserHandle(u *domain.User) string {
	if u == nil {
		return "unknown"
	}
	if u.Username != "" {
		return "@" + esc(u.Username)
	}
	if u.FirstName != "" {
		return esc(u.FirstName)
	}
	return shortID(u.ID)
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

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
