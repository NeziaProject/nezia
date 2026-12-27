// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

const (
	amnisRawBase  = "https://raw.githubusercontent.com/AmnisProject/amnis/main/lists/"
	tierBuiltin   = "builtin"
	tierCommunity = "community"
)

// BuiltinCatalog returns the canonical 17 curated & community ULM lists (100% Amnis parity).
func BuiltinCatalog() []CatalogItem {
	return []CatalogItem{
		// Default-enabled curated builtin lists (9)
		{
			ID: "ai", Name: "AI Services", Category: "ai", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "ChatGPT, Claude, Gemini, Perplexity, Cursor, Copilot, Midjourney, Grok",
			DescriptionRU: "ChatGPT, Claude, Gemini, Perplexity, Cursor, Copilot, Midjourney, Grok",
			URL:           amnisRawBase + "ai.txt",
		},
		{
			ID: "youtube", Name: "YouTube", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "YouTube video streaming, Google Video CDN, shorts & embeds",
			DescriptionRU: "YouTube, Google Video CDN, YouTube Music и Shorts",
			URL:           amnisRawBase + "youtube.txt",
		},
		{
			ID: "instagram", Name: "Instagram", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Instagram web, mobile API, stories & CDN",
			DescriptionRU: "Instagram, мобильное API, Stories и медиа-CDN",
			URL:           amnisRawBase + "instagram.txt",
		},
		{
			ID: "facebook", Name: "Facebook / Meta", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Facebook, Threads, Meta CDN & Oculus",
			DescriptionRU: "Facebook, Threads, Meta CDN и Oculus",
			URL:           amnisRawBase + "facebook.txt",
		},
		{
			ID: "discord", Name: "Discord", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Discord text, voice, media CDN & gateways",
			DescriptionRU: "Discord: чат, голосовые каналы, медиа-CDN и шлюзы",
			URL:           amnisRawBase + "discord.txt",
		},
		{
			ID: "telegram", Name: "Telegram (IPs + Domains)", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Telegram core DC CIDRs (IPv4), web, voice & media",
			DescriptionRU: "Telegram: подсети дата-центров (IPv4), веб-клиент, звонки и медиа",
			URL:           amnisRawBase + "telegram.txt",
		},
		{
			ID: "dev-tools", Name: "Dev Tools & Cloud", Category: "dev", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Docker Hub, JetBrains, Notion, Figma, Intel, NVIDIA, Cloudflare, Go/NPM",
			DescriptionRU: "Docker Hub, JetBrains, Notion, Figma, NVIDIA, Cloudflare, Go/NPM",
			URL:           amnisRawBase + "dev-tools.txt",
		},
		{
			ID: "streaming", Name: "Streaming & Entertainment", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Netflix, Twitch, SoundCloud, Vimeo, Crunchyroll",
			DescriptionRU: "Netflix, Twitch, SoundCloud, Vimeo, Crunchyroll",
			URL:           amnisRawBase + "streaming.txt",
		},
		{
			ID: "social-x", Name: "X (Twitter) & Social", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "X / Twitter, LinkedIn, Medium, Patreon, Reddit",
			DescriptionRU: "X (Twitter), LinkedIn, Medium, Patreon, Reddit",
			URL:           amnisRawBase + "social-x.txt",
		},
		// Optional curated builtin lists (4)
		{
			ID: "ru-gov-bypass", Name: "RU Gov & Banks (Direct Bypass)", Category: "bypass", Tier: tierBuiltin, RouteID: RouteBypass, DefaultEnabled: false,
			Description:   "Force Russian banking, Gosuslugi, marketplaces & local services direct",
			DescriptionRU: "Принудительный прямой выход для банков РФ, Госуслуг, маркетплейсов и локальных сервисов",
			URL:           amnisRawBase + "ru-gov-bypass.txt",
		},
		{
			ID: "gaming", Name: "Gaming Platforms", Category: "gaming", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Supercell, Riot, EA, Ubisoft, Battle.net, Epic, PlayStation, Xbox",
			DescriptionRU: "Supercell, Riot, EA, Ubisoft, Battle.net, Epic, PlayStation, Xbox",
			URL:           amnisRawBase + "gaming.txt",
		},
		{
			ID: "spotify", Name: "Spotify", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Spotify audio streaming, login & CDN",
			DescriptionRU: "Spotify: стриминг музыки, авторизация и CDN",
			URL:           amnisRawBase + "spotify.txt",
		},
		{
			ID: "messenger-calls", Name: "WhatsApp / Viber / Signal Calls", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "WhatsApp, Viber, Signal & FaceTime relay domains",
			DescriptionRU: "Звонки и медиа WhatsApp, Viber, Signal и FaceTime",
			URL:           amnisRawBase + "messenger-calls.txt",
		},
		// External community lists (4)
		{
			ID: "re-filter-domains", Name: "Re:filter Domains (Community)", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Community-maintained blocked domains list (1andrevich/Re-filter-lists)",
			DescriptionRU: "Большой список заблокированных доменов от сообщества (Re:filter)",
			URL:           "https://raw.githubusercontent.com/1andrevich/Re-filter-lists/main/domains_all.lst",
		},
		{
			ID: "re-filter-ip", Name: "Re:filter IPs & Subnets (Community)", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Community-maintained blocked IPv4/CIDR list (Re:filter)",
			DescriptionRU: "Список заблокированных IPv4/подсетей от сообщества (Re:filter)",
			URL:           "https://raw.githubusercontent.com/1andrevich/Re-filter-lists/main/ipsum.lst",
		},
		{
			ID: "antifilter-domains", Name: "Antifilter Community Domains", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Classic antifilter community domains registry",
			DescriptionRU: "Классический реестр доменов antifilter.download",
			URL:           "https://community.antifilter.download/list/domains.lst",
		},
		{
			ID: "antifilter-ips", Name: "Antifilter Community Subnets", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Classic antifilter community IPv4 CIDR subnets",
			DescriptionRU: "Классический реестр IPv4-подсетей antifilter.download",
			URL:           "https://community.antifilter.download/list/allyouneed.lst",
		},
	}
}

// DefaultEnabledCatalogIDs returns the IDs enabled by default when activating Smart Entry.
func DefaultEnabledCatalogIDs() []string {
	cat := BuiltinCatalog()
	out := make([]string, 0, 10)
	for _, item := range cat {
		if item.DefaultEnabled {
			out = append(out, item.ID)
		}
	}
	return out
}

// LookupCatalogItem finds a builtin catalog item by ID.
func LookupCatalogItem(id string) (CatalogItem, bool) {
	for _, item := range BuiltinCatalog() {
		if item.ID == id {
			return item, true
		}
	}
	return CatalogItem{}, false
}
