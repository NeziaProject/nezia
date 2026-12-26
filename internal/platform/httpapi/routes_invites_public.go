// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const invitePageCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

func (s *Server) handlePublicInvitePage(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("invite-get:"+clientIP(r), 30) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	lang := detectPublicLang(r)
	code := strings.TrimSpace(r.PathValue("code"))
	inv, err := s.store.GetInviteByCode(r.Context(), code)
	if err != nil {
		renderInviteErrorHTML(w, http.StatusNotFound, lang, false)
		return
	}
	if !inv.IsUsable(time.Now().UTC()) {
		exhausted := inv.RevokedAt == nil && (inv.ExpiresAt == nil || inv.ExpiresAt.After(time.Now().UTC()))
		renderInviteErrorHTML(w, http.StatusGone, lang, exhausted)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", invitePageCSP)
	_, _ = w.Write([]byte(renderInviteClaimHTML(inv, lang)))
}

func (s *Server) handlePublicInviteClaim(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("invite-post:"+clientIP(r), 10) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	lang := detectPublicLang(r)
	code := strings.TrimSpace(r.PathValue("code"))
	inv, err := s.store.GetInviteByCode(r.Context(), code)
	if err != nil {
		renderInviteErrorHTML(w, http.StatusNotFound, lang, false)
		return
	}
	if !inv.IsUsable(time.Now().UTC()) {
		exhausted := inv.RevokedAt == nil && (inv.ExpiresAt == nil || inv.ExpiresAt.After(time.Now().UTC()))
		renderInviteErrorHTML(w, http.StatusGone, lang, exhausted)
		return
	}

	if err = r.ParseForm(); err != nil {
		renderInviteErrorHTML(w, http.StatusBadRequest, lang, false)
		return
	}
	devName := strings.TrimSpace(r.FormValue("device_name"))
	if devName == "" {
		devName = "My VPN"
	}
	if len([]rune(devName)) > 64 {
		devName = string([]rune(devName)[:64])
	}

	user := &domain.User{
		FirstName: devName,
		Language:  lang,
	}
	if err = s.store.CreateUser(r.Context(), user); err != nil {
		writeDomainError(w, err)
		return
	}
	res, err := s.fleet.RedeemInvite(r.Context(), code, user, devName, "web-invite")
	if err != nil {
		_ = s.store.DeleteUser(r.Context(), user.ID)
		if errors.Is(err, domain.ErrInviteExhausted) {
			renderInviteErrorHTML(w, http.StatusGone, lang, true)
			return
		}
		renderInviteErrorHTML(w, http.StatusGone, lang, false)
		return
	}
	rawTok, _, err := s.delivery.IssueOrRotate(r.Context(), res.Peer.ID, user.ID, 24*30)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	http.Redirect(w, r, "/sub/"+rawTok+"?lang="+lang, http.StatusSeeOther)
}

func detectPublicLang(r *http.Request) string {
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	if lang == "ru" || lang == "en" {
		return lang
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept-Language")), "ru") {
		return "ru"
	}
	return "en"
}

func renderInviteClaimHTML(inv *domain.Invite, lang string) string {
	title, heading, subtitle := "Nezia VPN Invite", "You're invited to Nezia VPN", "Enter a name for your device to generate a personal VPN configuration."
	fieldLabel, placeholder, submitLabel := "Device name", "iPhone, MacBook, Home PC", "Get My VPN Config"
	remaining := "Unlimited activations"
	if inv.MaxUses > 0 {
		remaining = fmt.Sprintf("Remaining activations: %d of %d", max(0, inv.MaxUses-inv.UsedCount), inv.MaxUses)
	}
	if lang == "ru" {
		title, heading, subtitle = "Приглашение Nezia VPN", "Вас пригласили в Nezia VPN", "Укажите название устройства, чтобы получить личную конфигурацию VPN."
		fieldLabel, placeholder, submitLabel = "Название устройства", "iPhone, ноутбук, ПК", "Получить VPN-конфиг"
		remaining = "Безлимитное число активаций"
		if inv.MaxUses > 0 {
			remaining = fmt.Sprintf("Осталось активаций: %d из %d", max(0, inv.MaxUses-inv.UsedCount), inv.MaxUses)
		}
	}
	badge := ""
	if strings.TrimSpace(inv.Label) != "" {
		badge = `<div class="badge">` + html.EscapeString(inv.Label) + `</div>`
	}
	return fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">%s
<title>%s</title><style>%s</style></head><body><main>
<div class="brand-row">%s<span class="brand-name">Nezia</span>%s</div>
<h1>%s</h1><p class="muted">%s</p><p class="meta">%s</p>
<form method="POST" action="/invite/%s?lang=%s">
<label for="dn">%s</label>
<input id="dn" name="device_name" type="text" maxlength="64" required placeholder="%s" autofocus>
<button type="submit">%s</button>
</form></main></body></html>`,
		lang, publicFaviconTag, html.EscapeString(title), inviteBaseCSS, publicBrandMarkSVG, badge,
		html.EscapeString(heading), html.EscapeString(subtitle), html.EscapeString(remaining),
		html.EscapeString(inv.Code), lang,
		html.EscapeString(fieldLabel), html.EscapeString(placeholder), html.EscapeString(submitLabel),
	)
}

func renderInviteErrorHTML(w http.ResponseWriter, status int, lang string, exhausted bool) {
	title, heading, body := "Invite unavailable", "Invite link is unavailable", "This invite link is invalid, expired, or has been revoked. Please ask the administrator for a new invite."
	if exhausted {
		heading = "Invite limit reached"
		body = "All activations for this invite have already been used. Please ask the administrator for a new invite."
	}
	if lang == "ru" {
		title, heading, body = "Приглашение недоступно", "Ссылка-приглашение недействительна", "Эта ссылка истекла, была отозвана или не существует. Попросите администратора выдать новое приглашение."
		if exhausted {
			heading = "Лимит приглашения исчерпан"
			body = "Все активации по этой ссылке уже использованы. Попросите администратора выдать новое приглашение."
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", invitePageCSP)
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">%s
<title>%s</title><style>%s</style></head><body><main><div class="brand-row">%s<span class="brand-name">Nezia</span></div><h1>%s</h1><p class="muted">%s</p></main></body></html>`,
		lang, publicFaviconTag, html.EscapeString(title), inviteBaseCSS, publicBrandMarkSVG, html.EscapeString(heading), html.EscapeString(body))
}

const inviteBaseCSS = `:root{color-scheme:dark light;--bg:#09090b;--card:#111114;--fg:#f4f4f5;--muted:#a1a1aa;--accent:#f5b400;--border:#27272a}
@media(prefers-color-scheme:light){:root{--bg:#f4f4f5;--card:#fff;--fg:#18181b;--muted:#52525b;--accent:#ca8a04;--border:#e4e4e7}}
body{margin:0;padding:24px 16px;font:15px/1.5 system-ui,-apple-system,sans-serif;background:radial-gradient(560px circle at 50% 14%,rgba(245,180,0,.08),transparent 64%),var(--bg);color:var(--fg);display:flex;justify-content:center;align-items:center;min-height:100vh;box-sizing:border-box}
main{max-width:440px;width:100%;background:var(--card);border:1px solid var(--border);border-radius:16px;padding:24px;box-shadow:0 14px 36px rgba(0,0,0,.28)}
.brand-row{display:flex;align-items:center;gap:10px;margin-bottom:14px;padding-bottom:12px;border-bottom:1px solid var(--border)}
.brand-name{font-weight:700;font-size:15px;letter-spacing:-.02em}
h1{margin:0 0 8px;font-size:20px} .muted{color:var(--muted);font-size:14px;margin:0 0 12px}
.meta{color:var(--muted);font-size:12px;margin:0 0 18px}
.badge{margin-left:auto;display:inline-block;padding:3px 10px;border-radius:999px;border:1px solid var(--border);font-size:12px;color:var(--accent)}
label{display:block;font-size:13px;font-weight:600;margin-bottom:6px}
input{display:block;width:100%;box-sizing:border-box;padding:11px 12px;border-radius:10px;border:1px solid var(--border);background:var(--bg);color:var(--fg);font:inherit;margin-bottom:14px}
button{display:block;width:100%;padding:12px;border-radius:10px;border:none;background:var(--accent);color:#09090b;font:600 15px/1 system-ui,sans-serif;cursor:pointer}`
