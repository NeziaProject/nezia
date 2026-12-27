// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"strings"
	"testing"
)

func TestNormalizerAllFormatsAndURLValidation(t *testing.T) {
	t.Parallel()

	n := NewNormalizer()
	cases := []struct {
		in   string
		val  string
		kind ContentType
	}{
		{"# comment", "", TypeComment},
		{"||youtube.com^", "youtube.com", TypeAdBlock},
		{"address=/chatgpt.com/127.0.0.1", "chatgpt.com", TypeDomain},
		{"ipset=/discord.gg/vpn_dst", "discord.gg", TypeDomain},
		{"domain:claude.ai", "claude.ai", TypeDomain},
		{"- DOMAIN-SUFFIX,openai.com", "openai.com", TypeDomain},
		{"- IP-CIDR,198.51.100.0/24,no-resolve", "198.51.100.0/24", TypeCIDR},
		{`{"hostname": "203.0.113.42"}`, "203.0.113.42/32", TypeCIDR},
		{"0.0.0.0 instagram.com # inline", "instagram.com", TypeDomain},
		{"192.0.2.0/24", "192.0.2.0/24", TypeCIDR},
		{"*.Example.ORG.", "example.org", TypeDomain},
	}
	for _, tc := range cases {
		val, kind := n.ProcessLine(tc.in)
		if val != tc.val || kind != tc.kind {
			t.Errorf("ProcessLine(%q) = (%q, %d), want (%q, %d)", tc.in, val, kind, tc.val, tc.kind)
		}
	}

	gotURL := NormalizeListURL("https://github.com/AmnisProject/amnis/blob/main/lists/ai.txt")
	wantURL := "https://raw.githubusercontent.com/AmnisProject/amnis/main/lists/ai.txt"
	if gotURL != wantURL {
		t.Fatalf("NormalizeListURL = %q, want %q", gotURL, wantURL)
	}
	for _, bad := range []string{"http://example.com/a.txt", "https://127.0.0.1/a.txt", "https://10.0.0.1/a.txt", "https://localhost/x"} {
		if _, err := ValidateExternalURL(bad); err == nil {
			t.Fatalf("expected ValidateExternalURL(%q) to fail", bad)
		}
	}
}

func TestCompileRadixPriorityAndBypassPrecedence(t *testing.T) {
	t.Parallel()

	sources := []ListSource{
		{ID: "ai", RouteID: RouteVPN, Content: "openai.com\n198.51.100.0/24\n203.0.113.0/24\n"},
		{ID: "ru-gov-bypass", RouteID: RouteBypass, Content: "gosuslugi.ru\n203.0.113.0/24\n"},
	}
	res, err := Compile(context.Background(), sources, []string{"api.gosuslugi.ru"}, []string{"status.openai.com"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	if rid, src, ok := res.Engine.MatchWithSource("chat.openai.com"); !ok || rid != RouteVPN || src != "ai" {
		t.Fatalf("chat.openai.com = (%d,%q,%v), want VPN/ai", rid, src, ok)
	}
	// Custom bypass overrides catalog VPN on subdomain.
	if rid, src, ok := res.Engine.MatchWithSource("status.openai.com"); !ok || rid != RouteBypass || src != "custom-bypass" {
		t.Fatalf("status.openai.com = (%d,%q,%v), want Bypass/custom-bypass", rid, src, ok)
	}
	// Custom VPN overrides catalog bypass on narrower subdomain.
	if rid, src, ok := res.Engine.MatchWithSource("api.gosuslugi.ru"); !ok || rid != RouteVPN || src != "custom-vpn" {
		t.Fatalf("api.gosuslugi.ru = (%d,%q,%v), want VPN/custom-vpn", rid, src, ok)
	}
	// Bypass CIDR must be subtracted from VPN CIDRs.
	if len(res.VPNCIDRs) != 1 || res.VPNCIDRs[0] != "198.51.100.0/24" {
		t.Fatalf("VPNCIDRs = %v, want [198.51.100.0/24]", res.VPNCIDRs)
	}
	if len(res.BypassCIDRs) != 1 || res.BypassCIDRs[0] != "203.0.113.0/24" {
		t.Fatalf("BypassCIDRs = %v, want [203.0.113.0/24]", res.BypassCIDRs)
	}
	if len(BuiltinCatalog()) != 17 || len(DefaultEnabledCatalogIDs()) != 9 {
		t.Fatalf("unexpected builtin catalog counts: total=%d default=%d", len(BuiltinCatalog()), len(DefaultEnabledCatalogIDs()))
	}

	// P0-5: verify all 13 builtin Amnis lists point to real builtin/<cat>/<file>.list layout and legacy aliases resolve.
	builtinCount := 0
	for _, item := range BuiltinCatalog() {
		if item.Tier == tierBuiltin {
			builtinCount++
			if !strings.HasPrefix(item.URL, amnisRawBase+"builtin/") || !strings.HasSuffix(item.URL, ".list") {
				t.Fatalf("builtin item %q has non-canonical URL %q", item.ID, item.URL)
			}
		}
	}
	if builtinCount != 13 {
		t.Fatalf("expected 13 builtin lists, got %d", builtinCount)
	}
	for legacy, want := range map[string]string{
		"ai":            "amnis-ai-dev",
		"instagram":     "amnis-meta",
		"facebook":      "amnis-meta",
		"ru-gov-bypass": "amnis-ru-bypass",
		"spotify":       "amnis-music",
		"social-x":      "amnis-x",
	} {
		got, ok := LookupCatalogItem(legacy)
		if !ok || got.ID != want {
			t.Fatalf("LookupCatalogItem(%q) = (%q, %v), want %q", legacy, got.ID, ok, want)
		}
	}
}
