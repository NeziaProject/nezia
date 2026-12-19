// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import "strings"

// ClientAppLink is one download URL for a specific OS/platform.
type ClientAppLink struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
}

// ClientApp describes a recommended VPN client app ordered by priority.
type ClientApp struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Priority    int             `json:"priority"`
	Recommended bool            `json:"recommended,omitempty"`
	TagEN       string          `json:"tag_en"`
	TagRU       string          `json:"tag_ru"`
	NoteEN      string          `json:"note_en"`
	NoteRU      string          `json:"note_ru"`
	Links       []ClientAppLink `json:"links"`
}

// RecommendedClientApps returns official VPN client apps ordered by priority:
// DefaultVPN (#1, available in RU App Store) -> AmneziaVPN (#2) -> AmneziaWG (#3, .conf only) -> Amnis Router (#4).
func RecommendedClientApps() []ClientApp {
	return []ClientApp{
		{
			ID:          "defaultvpn",
			Name:        "DefaultVPN",
			Priority:    1,
			Recommended: true,
			TagEN:       "Recommended · iOS / Android / Desktop",
			TagRU:       "Рекомендуемый · работает в РФ App Store",
			NoteEN:      "Best first choice for iOS & RU App Store (supports vpn:// keys, AWG 3.1+ and cascade relays).",
			NoteRU:      "Главный выбор для iOS и РФ App Store: поддерживает vpn:// ключи, AWG 3.1+ и L4-релеи.",
			Links: []ClientAppLink{
				{Platform: "iOS / iPadOS (App Store)", URL: "https://apps.apple.com/app/defaultvpn/id6744725017"},
				{Platform: "GitHub Releases (Android / Desktop)", URL: "https://github.com/amnezia-vpn/DefaultVPN/releases"},
			},
		},
		{
			ID:       "amneziavpn",
			Name:     "AmneziaVPN",
			Priority: 2,
			TagEN:    "Universal · vpn:// & Multi-QR",
			TagRU:    "Универсальный · vpn:// и Multi-QR",
			NoteEN:   "Full-featured client (vpn:// keys & Multi-QR). Blocked in the Russian App Store on iOS — use DefaultVPN or AmneziaWG on iPhone/iPad in RU.",
			NoteRU:   "Основной клиент (vpn:// и Multi-QR). На iOS заблокирован в российском App Store — на iPhone/iPad в РФ используйте DefaultVPN или AmneziaWG.",
			Links: []ClientAppLink{
				{Platform: "Windows / macOS / Linux / Android (GitHub)", URL: "https://github.com/amnezia-vpn/amnezia-client/releases"},
				{Platform: "Official Downloads", URL: "https://amnezia.org/downloads"},
			},
		},
		{
			ID:       "amneziawg",
			Name:     "AmneziaWG",
			Priority: 3,
			TagEN:    ".conf files only (no vpn://)",
			TagRU:    "Только файлы .conf (без vpn://)",
			NoteEN:   "Warning: AmneziaWG ONLY understands .conf files (does NOT support vpn:// keys or Multi-QR). Lightweight native AWG 3.1+ client for iOS, Android, macOS, and Windows.",
			NoteRU:   "Важно: AmneziaWG понимает ТОЛЬКО файлы .conf (не поддерживает ключи vpn:// и Multi-QR). Лёгкий нативный клиент AWG 3.1+ для iOS, Android, macOS и Windows.",
			Links: []ClientAppLink{
				{Platform: "iOS / macOS (App Store)", URL: "https://apps.apple.com/app/amneziawg/id6478942365"},
				{Platform: "Android (Google Play)", URL: "https://play.google.com/store/apps/details?id=org.amnezia.awg"},
				{Platform: "Android APK (GitHub)", URL: "https://github.com/amnezia-vpn/amneziawg-android/releases"},
				{Platform: "Windows (GitHub)", URL: "https://github.com/amnezia-vpn/amneziawg-windows-client/releases"},
			},
		},
		{
			ID:       "amnis",
			Name:     "Amnis Router",
			Priority: 4,
			TagEN:    "Home Routers · Keenetic & OpenWrt",
			TagRU:    "Домашние роутеры · Keenetic и OpenWrt",
			NoteEN:   "Policy-based AmneziaWG 3.1+ routing with ULM 2.0 lists, relay auto-failover, and AMNIS_S2S.",
			NoteRU:   "Умная маршрутизация AmneziaWG 3.1+ на роутере с авто-failover релеев и списками ULM 2.0.",
			Links: []ClientAppLink{
				{Platform: "GitHub (Keenetic / OpenWrt)", URL: "https://github.com/AmnisProject/amnis"},
			},
		},
	}
}

// FormatClientAppsShareText builds a ready-to-share plain-text message with client download links.
func FormatClientAppsShareText(lang string) string {
	isRU := strings.EqualFold(lang, "ru")
	var b strings.Builder
	if isRU {
		b.WriteString("Приложения для подключения к VPN (AmneziaWG 3.1+):\n\n")
	} else {
		b.WriteString("Recommended VPN Client Apps (AmneziaWG 3.1+):\n\n")
	}
	apps := RecommendedClientApps()
	for i := range apps {
		app := &apps[i]
		note := app.NoteEN
		if isRU {
			note = app.NoteRU
		}
		b.WriteString(app.Name)
		if app.Recommended {
			if isRU {
				b.WriteString(" (Рекомендуется)")
			} else {
				b.WriteString(" (Recommended)")
			}
		}
		b.WriteString(" — ")
		b.WriteString(note)
		b.WriteByte('\n')
		for _, l := range app.Links {
			b.WriteString("  • ")
			b.WriteString(l.Platform)
			b.WriteString(": ")
			b.WriteString(l.URL)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}
