// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/delivery"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) registerDeliveryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /sub/{token}", s.handlePublicSub)
	mux.HandleFunc("GET /sub/{token}/conf", s.handlePublicSubConf)
	mux.HandleFunc("GET /invite/{code}", s.handlePublicInvitePage)
	mux.HandleFunc("POST /invite/{code}", s.handlePublicInviteClaim)
}

func (s *Server) handleGetPeerShare(w http.ResponseWriter, r *http.Request) {
	tok, err := s.store.GetActiveDeliveryTokenByPeer(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"active": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":           true,
		"created_at":       tok.CreatedAt,
		"expires_at":       tok.ExpiresAt,
		"access_count":     tok.AccessCount,
		"last_accessed_at": tok.LastAccessedAt,
	})
}

func (s *Server) handleIssuePeerShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TTLHours int `json:"ttl_hours"`
	}
	_ = decodeJSON(r, &req)
	if req.TTLHours <= 0 {
		req.TTLHours = 168
	}
	rawTok, tok, err := s.delivery.IssueOrRotate(r.Context(), r.PathValue("id"), actorFrom(r.Context()).AdminID, req.TTLHours)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"share_path": "/sub/" + rawTok,
		"created_at": tok.CreatedAt,
		"expires_at": tok.ExpiresAt,
	})
}

func (s *Server) handleRevokePeerShare(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.RevokeDeliveryTokensByPeer(r.Context(), r.PathValue("id"), time.Now().UTC())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"revoked": n})
}

func (s *Server) handlePublicSub(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("sub:"+clientIP(r), 30) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	rawTok := r.PathValue("token")
	q := r.URL.Query()
	mode := vpn.RelayURIMode(q.Get("cascade_mode"))
	payload, err := s.delivery.Resolve(r.Context(), rawTok, q.Get("relay"), mode)
	if err != nil {
		writeError(w, http.StatusNotFound, "delivery link is invalid or expired")
		return
	}

	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("ETag", `"`+payload.Revision+`"`)
	w.Header().Set("Vary", "Accept")

	payload.AttachSubURL(s.resolvePublicSubURL(r, rawTok))
	wantJSON := strings.EqualFold(q.Get("format"), "json") ||
		(strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") &&
			!strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html"))

	if wantJSON {
		if inm := strings.Trim(strings.TrimSpace(r.Header.Get("If-None-Match")), `"`); inm != "" && inm == payload.Revision {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		writeJSON(w, http.StatusOK, payload)
		return
	}

	lang := strings.ToLower(q.Get("lang"))
	if lang != "ru" && lang != "en" {
		if strings.Contains(strings.ToLower(r.Header.Get("Accept-Language")), "ru") {
			lang = "ru"
		} else {
			lang = "en"
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'; base-uri 'none'")
	_, _ = w.Write([]byte(renderSubHTML(payload, rawTok, lang)))
}

func (s *Server) handlePublicSubConf(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("sub:"+clientIP(r), 30) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	q := r.URL.Query()
	payload, err := s.delivery.Resolve(r.Context(), r.PathValue("token"), q.Get("relay"), vpn.RelayURIMode(q.Get("cascade_mode")))
	if err != nil {
		writeError(w, http.StatusNotFound, "delivery link is invalid or expired")
		return
	}
	if payload.ConfText == "" {
		writeError(w, http.StatusUnprocessableEntity, "config does not have a downloadable .conf")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", payload.Filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	_, _ = w.Write([]byte(payload.ConfText))
}

func renderSubHTML(p *delivery.Payload, token, lang string) string {
	title, copyLabel, dlLabel, routerHint := "Nezia VPN Setup", "Copy vpn:// Key", "Download .conf", "Amnis Router (Keenetic / OpenWrt)"
	if lang == "ru" {
		title, copyLabel, dlLabel, routerHint = "Подключение Nezia VPN", "Скопировать vpn:// ключ", "Скачать .conf", "Роутер Amnis (Keenetic / OpenWrt)"
	}

	var routeLinks strings.Builder
	for _, rt := range p.Routes {
		cls := "pill"
		if rt.ID == p.SelectedRouteID {
			cls += " active"
		}
		fmt.Fprintf(&routeLinks, `<a class="%s" href="/sub/%s?relay=%s&lang=%s">%s</a>`,
			cls, html.EscapeString(token), html.EscapeString(rt.ID), lang, html.EscapeString(rt.Label))
	}

	var amnisBlock strings.Builder
	if p.Amnis != nil {
		if p.Amnis.Commands.AddSub != "" {
			amnisBlock.WriteString(p.Amnis.Commands.AddSub + "\n")
		}
		if p.Amnis.Commands.SetProfile != "" {
			amnisBlock.WriteString(p.Amnis.Commands.SetProfile + "\n")
		}
		if p.Amnis.Commands.FailoverSet != "" {
			amnisBlock.WriteString(p.Amnis.Commands.FailoverSet + "\n")
		}
		for _, rcmd := range p.Amnis.Commands.S2SRoutes {
			amnisBlock.WriteString(rcmd + "\n")
		}
	}
	amnisCmd := strings.TrimSpace(amnisBlock.String())
	if amnisCmd == "" {
		amnisCmd = fmt.Sprintf("amnis vpn set '%s'", p.VPNURI)
	}
	var appsBlock strings.Builder
	appsTitle := "VPN Client Apps (DefaultVPN recommended for iOS / RU)"
	if lang == "ru" {
		appsTitle = "Приложения VPN (DefaultVPN рекомендуется для iOS / РФ)"
	}
	apps := vpn.RecommendedClientApps()
	for i := range apps {
		app := &apps[i]
		if len(app.Links) == 0 {
			continue
		}
		fmt.Fprintf(&appsBlock, `<div style="margin-top:8px"><b>%s</b>`, html.EscapeString(app.Name))
		for _, l := range app.Links {
			fmt.Fprintf(&appsBlock, ` · <a style="color:var(--accent)" href="%s" target="_blank" rel="noreferrer">%s</a>`,
				html.EscapeString(l.ResolvedURL(lang)), html.EscapeString(l.ResolvedPlatform(lang)))
		}
		appsBlock.WriteString(`</div>`)
	}
	return fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">%s
<title>%s — %s</title><style>
:root{color-scheme:dark light;--bg:#09090b;--card:#111114;--fg:#f4f4f5;--muted:#a1a1aa;--accent:#f5b400;--border:#27272a}
@media(prefers-color-scheme:light){:root{--bg:#f4f4f5;--card:#fff;--fg:#18181b;--muted:#52525b;--accent:#ca8a04;--border:#e4e4e7}}
body{margin:0;padding:24px 16px;font:15px/1.5 system-ui,-apple-system,sans-serif;background:radial-gradient(560px circle at 50%% 8%%,rgba(245,180,0,.08),transparent 64%%),var(--bg);color:var(--fg);display:flex;justify-content:center;min-height:100vh;box-sizing:border-box}
main{max-width:520px;width:100%%;align-self:flex-start;background:var(--card);border:1px solid var(--border);border-radius:16px;padding:24px;box-shadow:0 14px 36px rgba(0,0,0,.28)}
.head{display:flex;align-items:center;gap:12px;padding-bottom:14px;margin-bottom:14px;border-bottom:1px solid var(--border)}
h1{margin:0;font-size:19px;line-height:1.25} .muted{color:var(--muted);font-size:13px}
.pills{display:flex;flex-wrap:wrap;gap:8px;margin:14px 0}
.pill{padding:6px 12px;border-radius:999px;border:1px solid var(--border);color:var(--fg);text-decoration:none;font-size:13px}
.pill.active{background:var(--accent);color:#09090b;border-color:var(--accent);font-weight:600}
button,a.btn{display:block;width:100%%;box-sizing:border-box;text-align:center;padding:12px;border-radius:10px;border:1px solid var(--border);margin-top:10px;font-weight:600;text-decoration:none;cursor:pointer}
button.primary{background:var(--accent);color:#09090b;border-color:var(--accent)}
a.btn{background:transparent;color:var(--fg)}
pre{overflow:auto;padding:10px;border-radius:8px;border:1px solid var(--border);font:12px/1.4 ui-monospace,monospace}
</style></head><body><main>
<div class="head">%s<div><h1>%s</h1><div class="muted">%s · %s · rev %s</div></div></div>
<div class="pills">%s</div>
<button class="primary" onclick="navigator.clipboard.writeText(document.getElementById('u').textContent)">%s</button>
<a class="btn" href="/sub/%s/conf?relay=%s">%s</a>
<details style="margin-top:16px" open><summary class="muted">%s</summary><div class="muted">%s</div></details>
<details style="margin-top:12px"><summary class="muted">%s</summary><pre>%s</pre></details>
<pre id="u" style="display:none">%s</pre>
</main></body></html>`,
		lang, publicFaviconTag, html.EscapeString(title), html.EscapeString(p.DisplayName),
		publicBrandMarkSVG, html.EscapeString(p.DisplayName), html.EscapeString(strings.ToUpper(p.Protocol)),
		html.EscapeString(p.SelectedRouteLabel), html.EscapeString(p.Revision),
		routeLinks.String(), html.EscapeString(copyLabel),
		html.EscapeString(token), html.EscapeString(p.SelectedRouteID), html.EscapeString(dlLabel),
		html.EscapeString(appsTitle), appsBlock.String(),
		html.EscapeString(routerHint), html.EscapeString(amnisCmd), html.EscapeString(p.VPNURI),
	)
}

func (s *Server) resolvePublicSubURL(r *http.Request, rawTok string) string {
	if setting, err := s.store.GetSetting(r.Context(), "public_base_url"); err == nil {
		if base := strings.TrimRight(strings.TrimSpace(setting.Value), "/"); base != "" {
			return base + "/sub/" + rawTok
		}
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return scheme + "://" + host + "/sub/" + rawTok
}
