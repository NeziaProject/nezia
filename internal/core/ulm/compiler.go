// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"sort"
	"strings"
)

// Compile parses all fetched list sources plus custom VPN/bypass entries into an active
// RadixEngine and sorted IPv4 CIDR sets (bypass always takes precedence over VPN).
func Compile(ctx context.Context, sources []ListSource, customVPN, customBypass []string) (*CompiledResult, error) {
	norm := NewNormalizer()
	eng := NewRadixEngine()
	vpnCIDRs := make(map[string]bool)
	bypCIDRs := make(map[string]bool)
	counts := make(map[string]int, len(sources)+2)

	for _, src := range sources {
		if strings.TrimSpace(src.Content) == "" {
			continue
		}
		count := 0
		err := norm.Normalize(ctx, strings.NewReader(src.Content), func(val string, ctype ContentType) {
			count++
			switch ctype {
			case TypeCIDR:
				if src.RouteID == RouteBypass {
					bypCIDRs[val] = true
				} else {
					vpnCIDRs[val] = true
				}
			case TypeDomain, TypeAdBlock:
				eng.Add(val, src.RouteID, src.ID)
			}
		})
		if err != nil {
			return nil, err
		}
		counts[src.ID] = count
	}

	applyCustom := func(entries []string, route RouteID, sourceName string) {
		count := 0
		for _, raw := range entries {
			val, ctype := norm.ProcessLine(raw)
			if val == "" {
				continue
			}
			count++
			switch ctype {
			case TypeCIDR:
				if route == RouteBypass {
					bypCIDRs[val] = true
					delete(vpnCIDRs, val)
				} else if !bypCIDRs[val] {
					vpnCIDRs[val] = true
				}
			case TypeDomain, TypeAdBlock:
				eng.AddWithPriority(val, route, sourceName, PriorityCustom)
			}
		}
		if count > 0 {
			counts[sourceName] = count
		}
	}

	applyCustom(customVPN, RouteVPN, "custom-vpn")
	applyCustom(customBypass, RouteBypass, "custom-bypass")

	// Enforce bypass precedence on CIDRs.
	for cidr := range bypCIDRs {
		delete(vpnCIDRs, cidr)
	}

	vpnDom, bypDom := eng.Counts()
	return &CompiledResult{
		Engine:        eng,
		VPNCIDRs:      sortedMapKeys(vpnCIDRs),
		BypassCIDRs:   sortedMapKeys(bypCIDRs),
		VPNDomains:    vpnDom,
		BypassDomains: bypDom,
		PerListCounts: counts,
	}, nil
}

// PreviewText normalizes a raw external list body and returns counts + sample entries for WebUI preview.
func PreviewText(ctx context.Context, normalizedURL, body string) (*PreviewResult, error) {
	norm := NewNormalizer()
	res := &PreviewResult{
		NormalizedURL: normalizedURL,
		SampleDomains: make([]string, 0, 8),
		SampleCIDRs:   make([]string, 0, 8),
	}
	seenDom := make(map[string]bool)
	seenCIDR := make(map[string]bool)
	err := norm.Normalize(ctx, strings.NewReader(body), func(val string, ctype ContentType) {
		switch ctype {
		case TypeDomain, TypeAdBlock:
			if !seenDom[val] {
				seenDom[val] = true
				res.DomainsCount++
				if len(res.SampleDomains) < 8 {
					res.SampleDomains = append(res.SampleDomains, val)
				}
			}
		case TypeCIDR:
			if !seenCIDR[val] {
				seenCIDR[val] = true
				res.CIDRsCount++
				if len(res.SampleCIDRs) < 8 {
					res.SampleCIDRs = append(res.SampleCIDRs, val)
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if res.DomainsCount == 0 && res.CIDRsCount == 0 {
		res.Warnings = append(res.Warnings, "No valid domains or IPv4 CIDRs detected in this file.")
	}
	return res, nil
}

func sortedMapKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
