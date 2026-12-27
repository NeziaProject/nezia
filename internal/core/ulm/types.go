// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package ulm implements the pure-Go Universal List Manager 2.0 (Amnis parity) for
// Mode B Smart Entry: curated catalog metadata, multi-format stream normalizer,
// zero-allocation reversed-label RadixEngine, and CIDR/domain compiler.
package ulm

// ContentType classifies one normalized input line.
type ContentType uint8

// Supported normalized entry types.
const (
	TypeUnknown ContentType = iota
	TypeDomain
	TypeCIDR
	TypeAdBlock
	TypeComment
)

// RouteID identifies the routing contour for a matched domain or CIDR.
type RouteID uint32

// Canonical Smart Entry routing contours.
const (
	RouteBypass RouteID = 0 // Direct RU WAN bypass (highest precedence at equal priority)
	RouteVPN    RouteID = 1 // Backbone Exit VPN (fwmark 0x10 -> table 100)
)

// CatalogItem describes one curated or community ULM list (Amnis catalog parity).
type CatalogItem struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Category       string  `json:"category"` // ai|dev|media|messengers|social|bypass|gaming|community
	Description    string  `json:"description"`
	DescriptionRU  string  `json:"description_ru"`
	URL            string  `json:"url"`
	RouteID        RouteID `json:"route_id"`
	DefaultEnabled bool    `json:"default_enabled"`
	Tier           string  `json:"tier"` // builtin | community
}

// ExternalList declares a user-added HTTPS list URL in SmartEntryPolicy.
type ExternalList struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	URL     string  `json:"url"`
	RouteID RouteID `json:"route_id"`
	Enabled bool    `json:"enabled"`
}

// ListSource pairs a list's metadata with its raw text content for pure-Go compilation.
type ListSource struct {
	ID      string
	RouteID RouteID
	Content string
}

// CompiledResult holds the ready-to-swap RadixEngine and sorted CIDR sets for table inet brain.
type CompiledResult struct {
	Engine        *RadixEngine
	VPNCIDRs      []string
	BypassCIDRs   []string
	VPNDomains    int
	BypassDomains int
	PerListCounts map[string]int
}

// PreviewResult summarizes a single fetched external list for the WebUI preview tool.
type PreviewResult struct {
	NormalizedURL string   `json:"normalized_url"`
	DomainsCount  int      `json:"domains_count"`
	CIDRsCount    int      `json:"cidrs_count"`
	SampleDomains []string `json:"sample_domains"`
	SampleCIDRs   []string `json:"sample_cidrs"`
	Warnings      []string `json:"warnings,omitempty"`
}
