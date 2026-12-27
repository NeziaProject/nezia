// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import "strings"

const (
	amnisRawBase  = "https://raw.githubusercontent.com/AmnisProject/amnis/main/lists/"
	tierBuiltin   = "builtin"
	tierCommunity = "community"
)

// resolveCatalogAlias maps v1.11.0 short IDs onto canonical Amnis catalog.yaml IDs
// so existing saved SmartEntryPolicy configs migrate seamlessly without 404s (P0-5).
func resolveCatalogAlias(id string) string {
	switch id {
	case "ai":
		return "amnis-ai-dev"
	case "dev-tools":
		return "amnis-dev-tools"
	case "youtube":
		return "amnis-youtube"
	case "spotify":
		return "amnis-music"
	case "telegram":
		return "amnis-telegram"
	case "discord":
		return "amnis-discord"
	case "instagram", "facebook":
		return "amnis-meta"
	case "social-x":
		return "amnis-x"
	case "ru-gov-bypass":
		return "amnis-ru-bypass"
	case "streaming":
		return "amnis-streaming"
	case "messenger-calls":
		return "amnis-calls"
	case "gaming":
		return "amnis-gaming"
	case "re-filter-domains", "re-filter-ip":
		return "refilter-community"
	case "antifilter-domains", "antifilter-ips":
		return "antifilter-community"
	default:
		return id
	}
}

// BuiltinCatalog returns the canonical 17 curated & community ULM lists aligned 1:1
// with AmnisProject/amnis/lists/catalog.yaml (13 builtin + 4 community, P0-5).
func BuiltinCatalog() []CatalogItem {
	return []CatalogItem{
		// Default-enabled curated builtin lists (9)
		{
			ID: "amnis-ai-dev", Name: "Amnis AI & Coding Agents", Category: "ai", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "ChatGPT, Claude, Gemini, Cursor, Windsurf, Copilot, Perplexity & HuggingFace",
			DescriptionRU: "ChatGPT, Claude, Gemini, Cursor, Windsurf, Copilot, Perplexity и HuggingFace",
			URL:           amnisRawBase + "builtin/ai/amnis-ai-dev.list",
		},
		{
			ID: "amnis-dev-tools", Name: "Amnis Developer & Cloud Tools", Category: "dev", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Docker Hub, JetBrains, Notion, Figma, Atlassian, Vercel, Linear & Canva",
			DescriptionRU: "Docker Hub, JetBrains, Notion, Figma, Atlassian, Vercel, Linear и Canva",
			URL:           amnisRawBase + "builtin/dev/amnis-dev-tools.list",
		},
		{
			ID: "amnis-youtube", Name: "Amnis YouTube Full", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "YouTube Web, Mobile, Smart TV, Cast, Music & Google Video CDN",
			DescriptionRU: "YouTube: веб, мобильные клиенты, Smart TV, Music и Google Video CDN",
			URL:           amnisRawBase + "builtin/media/amnis-youtube.list",
		},
		{
			ID: "amnis-music", Name: "Amnis Music Streaming", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Spotify, SoundCloud, Tidal, Deezer, Bandcamp & Last.fm",
			DescriptionRU: "Spotify, SoundCloud, Tidal, Deezer, Bandcamp и Last.fm",
			URL:           amnisRawBase + "builtin/media/amnis-music.list",
		},
		{
			ID: "amnis-telegram", Name: "Amnis Telegram Full (L7 + L3)", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Telegram Web, Mobile, Desktop, Media CDN, TON + official DC IPv4 CIDRs",
			DescriptionRU: "Telegram: клиенты, медиа-CDN, TON и официальные подсети дата-центров IPv4",
			URL:           amnisRawBase + "builtin/messengers/amnis-telegram.list",
		},
		{
			ID: "amnis-discord", Name: "Amnis Discord Full", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Discord text, voice signaling, media CDN & gateways",
			DescriptionRU: "Discord: чат, голосовые каналы, медиа-CDN и шлюзы",
			URL:           amnisRawBase + "builtin/messengers/amnis-discord.list",
		},
		{
			ID: "amnis-meta", Name: "Amnis Meta (Instagram & Facebook)", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "Instagram, Facebook, Messenger, Threads & Meta media CDNs",
			DescriptionRU: "Instagram, Facebook, Messenger, Threads и медиа-CDN Meta",
			URL:           amnisRawBase + "builtin/social/amnis-meta.list",
		},
		{
			ID: "amnis-x", Name: "Amnis X (Twitter) & Grok", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: true,
			Description:   "X.com, Twitter, t.co, twimg media CDN & Grok AI",
			DescriptionRU: "X.com, Twitter, t.co, twimg CDN и Grok AI",
			URL:           amnisRawBase + "builtin/social/amnis-x.list",
		},
		{
			ID: "amnis-ru-bypass", Name: "Amnis RU Direct Bypass (Banks & Gov)", Category: "bypass", Tier: tierBuiltin, RouteID: RouteBypass, DefaultEnabled: true,
			Description:   "Force Russian banking, Gosuslugi, marketplaces & local services direct",
			DescriptionRU: "Принудительный прямой выход для банков РФ, Госуслуг, маркетплейсов и локальных сервисов",
			URL:           amnisRawBase + "builtin/bypass/amnis-ru-bypass.list",
		},
		// Optional curated builtin lists (4)
		{
			ID: "amnis-streaming", Name: "Amnis Video Streaming", Category: "media", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Netflix, Crunchyroll, Twitch, Vimeo, Disney+ & Max",
			DescriptionRU: "Netflix, Crunchyroll, Twitch, Vimeo, Disney+ и Max",
			URL:           amnisRawBase + "builtin/media/amnis-streaming.list",
		},
		{
			ID: "amnis-calls", Name: "Amnis Voice & Messaging Calls", Category: "messengers", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Signal, WhatsApp media/calls, Element/Matrix & Zoom",
			DescriptionRU: "Звонки и медиа Signal, WhatsApp, Element/Matrix и Zoom",
			URL:           amnisRawBase + "builtin/messengers/amnis-calls.list",
		},
		{
			ID: "amnis-social-other", Name: "Amnis Social & Publishing", Category: "social", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "LinkedIn, Medium, Substack, Patreon, Quora & Pinterest",
			DescriptionRU: "LinkedIn, Medium, Substack, Patreon, Quora и Pinterest",
			URL:           amnisRawBase + "builtin/social/amnis-social-other.list",
		},
		{
			ID: "amnis-gaming", Name: "Amnis Gaming Platforms", Category: "gaming", Tier: tierBuiltin, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "PlayStation, Xbox, Nintendo, Supercell, Riot, EA, Ubisoft, Epic & Battle.net",
			DescriptionRU: "PlayStation, Xbox, Nintendo, Supercell, Riot, EA, Ubisoft, Epic и Battle.net",
			URL:           amnisRawBase + "builtin/gaming/amnis-gaming.list",
		},
		// External community lists (4)
		{
			ID: "itdog-inside", Name: "ITDog Inside (RU Community)", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Curated RU blocked domains (~1,200 domains)",
			DescriptionRU: "Курируемый список заблокированных в РФ доменов (ITDog Inside)",
			URL:           "https://raw.githubusercontent.com/itdoginfo/allow-domains/main/Russia/inside-raw.lst",
		},
		{
			ID: "itdog-geoblock", Name: "ITDog Geoblock (Community)", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Foreign services blocking Russian IPs (~500 domains)",
			DescriptionRU: "Зарубежные сервисы с геоблокировкой РФ (ITDog Geoblock)",
			URL:           "https://raw.githubusercontent.com/itdoginfo/allow-domains/main/Categories/geoblock.lst",
		},
		{
			ID: "refilter-community", Name: "Re:filter Community", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Community-maintained Re:filter domain list",
			DescriptionRU: "Список заблокированных доменов от сообщества Re:filter",
			URL:           "https://raw.githubusercontent.com/1andrevich/Re-filter-lists/main/community.lst",
		},
		{
			ID: "antifilter-community", Name: "Antifilter Community", Category: "community", Tier: tierCommunity, RouteID: RouteVPN, DefaultEnabled: false,
			Description:   "Classic antifilter community domains registry",
			DescriptionRU: "Классический реестр доменов antifilter.download",
			URL:           "https://community.antifilter.download/list/domains.lst",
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

// LookupCatalogItem finds a builtin catalog item by canonical ID or legacy v1.11.0 alias.
func LookupCatalogItem(id string) (CatalogItem, bool) {
	key := resolveCatalogAlias(strings.TrimSpace(id))
	for _, item := range BuiltinCatalog() {
		if item.ID == key {
			return item, true
		}
	}
	return CatalogItem{}, false
}
