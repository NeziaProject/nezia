// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import "strings"

// ClientAppLink is one verified store or mirror download URL for a specific OS.
type ClientAppLink struct {
	OS         string `json:"os"` // ios | android | desktop | router
	Platform   string `json:"platform"`
	PlatformRU string `json:"platform_ru,omitempty"`
	URL        string `json:"url"`
	URLRU      string `json:"url_ru,omitempty"`
}

// ResolvedPlatform returns the localized button label for lang.
func (l *ClientAppLink) ResolvedPlatform(lang string) string {
	if strings.EqualFold(lang, "ru") && l.PlatformRU != "" {
		return l.PlatformRU
	}
	return l.Platform
}

// ResolvedURL returns the localized URL for lang (e.g. Russian mirror path).
func (l *ClientAppLink) ResolvedURL(lang string) string {
	if strings.EqualFold(lang, "ru") && l.URLRU != "" {
		return l.URLRU
	}
	return l.URL
}

// ClientApp describes an official VPN client app (zero GitHub links for end users).
type ClientApp struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Priority    int             `json:"priority"`
	Recommended bool            `json:"recommended,omitempty"`
	Platforms   []string        `json:"platforms"` // ios | android | desktop | router
	TagEN       string          `json:"tag_en"`
	TagRU       string          `json:"tag_ru"`
	NoteEN      string          `json:"note_en"`
	NoteRU      string          `json:"note_ru"`
	Links       []ClientAppLink `json:"links"`
}

const (
	amneziaMirrorEN = "https://storage.googleapis.com/amnezia/amnezia.org?m-path=/en/downloads"
	amneziaMirrorRU = "https://storage.googleapis.com/amnezia/amnezia.org?m-path=/ru/downloads"
)

// RecommendedClientApps returns official VPN client apps ordered by user friendliness,
// using verified store links and the official Amnezia mirror (no GitHub URLs).
func RecommendedClientApps() []ClientApp {
	return []ClientApp{
		{
			ID:          "defaultvpn",
			Name:        "DefaultVPN",
			Priority:    1,
			Recommended: true,
			Platforms:   []string{"ios"},
			TagEN:       "Best for iOS · RU App Store",
			TagRU:       "Лучший для iPhone / iPad (РФ App Store)",
			NoteEN:      "Official lightweight client for iOS 16+ / iPadOS. Available in the Russian App Store, supports vpn:// keys and .conf files.",
			NoteRU:      "Официальный клиент от команды Amnezia для iPhone и iPad (iOS 16+). Доступен в российском App Store, понимает ключи vpn:// и файлы .conf.",
			Links: []ClientAppLink{
				{
					OS:         "ios",
					Platform:   "iPhone / iPad (App Store)",
					PlatformRU: "iPhone / iPad (App Store)",
					URL:        "https://apps.apple.com/app/defaultvpn/id6744725017",
				},
			},
		},
		{
			ID:          "amneziavpn",
			Name:        "AmneziaVPN",
			Priority:    2,
			Recommended: true,
			Platforms:   []string{"android", "desktop", "ios"},
			TagEN:       "Best for Android & Desktop · vpn:// & QR",
			TagRU:       "Лучший для Android, Windows, macOS, Linux",
			NoteEN:      "Primary full-featured client supporting vpn:// keys, .conf files, and Multi-QR. On iOS, requires a non-RU Apple ID (use DefaultVPN in RU).",
			NoteRU:      "Основной клиент с поддержкой ключей vpn://, файлов .conf и QR-кодов. Скачивается с официального зеркала без блокировок (на iOS в РФ используйте DefaultVPN).",
			Links: []ClientAppLink{
				{
					OS:         "android",
					Platform:   "Android (Google Play)",
					PlatformRU: "Android (Google Play)",
					URL:        "https://play.google.com/store/apps/details?id=org.amnezia.vpn",
				},
				{
					OS:         "desktop",
					Platform:   "Windows / macOS / Linux (Mirror)",
					PlatformRU: "Windows / macOS / Linux (Зеркало)",
					URL:        amneziaMirrorEN,
					URLRU:      amneziaMirrorRU,
				},
				{
					OS:         "android",
					Platform:   "Android APK (Mirror)",
					PlatformRU: "Android APK (Зеркало)",
					URL:        amneziaMirrorEN,
					URLRU:      amneziaMirrorRU,
				},
				{
					OS:         "ios",
					Platform:   "iOS (Non-RU App Store)",
					PlatformRU: "iPhone / iPad (не-РФ App Store)",
					URL:        "https://apps.apple.com/app/amneziavpn/id1600529900",
				},
			},
		},
		{
			ID:        "amneziawg",
			Name:      "AmneziaWG",
			Priority:  3,
			Platforms: []string{"ios", "android", "desktop"},
			TagEN:     ".conf files only (no vpn://)",
			TagRU:     "Запасной · только файлы .conf",
			NoteEN:    "Minimal native AmneziaWG 3.1+ client. Accepts .conf files and single QR codes only (does NOT support vpn:// keys).",
			NoteRU:    "Минималистичный нативный клиент AmneziaWG 3.1+. Понимает ТОЛЬКО файлы .conf (ключи vpn:// не поддерживает).",
			Links: []ClientAppLink{
				{
					OS:         "ios",
					Platform:   "iOS / macOS (App Store)",
					PlatformRU: "iOS / macOS (App Store)",
					URL:        "https://apps.apple.com/app/amneziawg/id6478942365",
				},
				{
					OS:         "android",
					Platform:   "Android (Google Play)",
					PlatformRU: "Android (Google Play)",
					URL:        "https://play.google.com/store/apps/details?id=org.amnezia.awg",
				},
				{
					OS:         "desktop",
					Platform:   "macOS (App Store)",
					PlatformRU: "macOS (App Store)",
					URL:        "https://apps.apple.com/app/amneziawg/id6478942365",
				},
			},
		},
		{
			ID:        "amnis",
			Name:      "Amnis Router",
			Priority:  4,
			Platforms: []string{"router"},
			TagEN:     "Home Routers · Keenetic & OpenWrt",
			TagRU:     "Домашние роутеры · Keenetic и OpenWrt",
			NoteEN:    "Automatic AmneziaWG 3.1+ routing on your home router via subscription link (/sub) or router peer config.",
			NoteRU:    "Автоматическая настройка VPN на домашнем роутере Keenetic или OpenWrt по ссылке подписки (/sub) или конфигу роутера.",
			Links:     []ClientAppLink{},
		},
	}
}

// FormatClientAppsShareText builds a friendly plain-text setup guide organized by device (no GitHub URLs).
func FormatClientAppsShareText(lang string) string {
	if strings.EqualFold(lang, "ru") {
		return strings.TrimSpace(`📱 Как подключиться к VPN (AmneziaWG 3.1+):

1. iPhone / iPad (РФ App Store):
• DefaultVPN (рекомендуется, vpn:// и .conf): https://apps.apple.com/app/defaultvpn/id6744725017
• AmneziaWG (запасной, только .conf): https://apps.apple.com/app/amneziawg/id6478942365

2. Android:
• AmneziaVPN (Google Play): https://play.google.com/store/apps/details?id=org.amnezia.vpn
• AmneziaVPN APK (зеркало без блокировок): ` + amneziaMirrorRU + `
• AmneziaWG (только .conf): https://play.google.com/store/apps/details?id=org.amnezia.awg

3. Windows / macOS / Linux:
• AmneziaVPN (официальное зеркало): ` + amneziaMirrorRU + `
• AmneziaWG для macOS (App Store, .conf): https://apps.apple.com/app/amneziawg/id6478942365

После установки скопируйте ключ vpn:// (или файл .conf) и нажмите «+» → «Вставить ключ» / «Импорт из файла».`)
	}
	return strings.TrimSpace(`📱 How to connect to VPN (AmneziaWG 3.1+):

1. iPhone / iPad:
• DefaultVPN (recommended, vpn:// & .conf): https://apps.apple.com/app/defaultvpn/id6744725017
• AmneziaVPN (App Store): https://apps.apple.com/app/amneziavpn/id1600529900
• AmneziaWG (.conf only): https://apps.apple.com/app/amneziawg/id6478942365

2. Android:
• AmneziaVPN (Google Play): https://play.google.com/store/apps/details?id=org.amnezia.vpn
• AmneziaVPN APK (official mirror): ` + amneziaMirrorEN + `
• AmneziaWG (.conf only): https://play.google.com/store/apps/details?id=org.amnezia.awg

3. Windows / macOS / Linux:
• AmneziaVPN (official mirror): ` + amneziaMirrorEN + `
• AmneziaWG for macOS (App Store, .conf): https://apps.apple.com/app/amneziawg/id6478942365

After installing, copy your vpn:// key (or download the .conf file) and import it in the app.`)
}
