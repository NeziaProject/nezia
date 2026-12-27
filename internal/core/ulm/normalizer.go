// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"

	"golang.org/x/net/idna"
)

const (
	defaultScannerBuf = 64 * 1024
	defaultMaxLineLen = 1024 * 1024
)

// Normalizer streams heterogeneous domain/CIDR lists into canonical ASCII domains and IPv4 CIDRs.
type Normalizer struct {
	profile *idna.Profile
}

// NewNormalizer creates a multi-format ULM stream normalizer (Amnis parity).
func NewNormalizer() *Normalizer {
	return &Normalizer{profile: idna.Lookup}
}

// Normalize scans r line-by-line and invokes callback for every valid domain or IPv4 CIDR.
func (n *Normalizer) Normalize(ctx context.Context, r io.Reader, callback func(string, ContentType)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, defaultScannerBuf), defaultMaxLineLen)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		content, ctype := n.ProcessLine(scanner.Text())
		if ctype != TypeComment && ctype != TypeUnknown && content != "" {
			callback(content, ctype)
		}
	}
	return scanner.Err()
}

// ProcessLine parses a single raw list line across 8 supported formats.
func (n *Normalizer) ProcessLine(line string) (string, ContentType) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") ||
		strings.HasPrefix(line, "//") || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "@@") {
		return "", TypeComment
	}

	// 1. AdBlock syntax (||domain.com^)
	if strings.HasPrefix(line, "||") && strings.HasSuffix(line, "^") {
		dom := strings.TrimSuffix(strings.TrimPrefix(line, "||"), "^")
		if cleaned := n.cleanDomain(dom); cleaned != "" {
			return cleaned, TypeAdBlock
		}
		return "", TypeUnknown
	}

	// 2. dnsmasq / ipset / nftset syntax
	if dom, ok := parseDnsmasqLine(line); ok {
		if cleaned := n.cleanDomain(dom); cleaned != "" {
			return cleaned, TypeDomain
		}
		return "", TypeUnknown
	}

	// 3. v2fly / geosite / Clash rule prefixes
	if val, ctype, ok := n.parseRulePrefixLine(line); ok {
		return val, ctype
	}

	// 4. JSON hostname/domain/ip lines (Amnezia / community JSON)
	if dom, ok := parseJSONHostnameLine(line); ok {
		if ip, ipNet, err := net.ParseCIDR(dom); err == nil && ip.To4() != nil {
			return ipNet.String(), TypeCIDR
		}
		if ip := net.ParseIP(dom); ip != nil && ip.To4() != nil {
			return ip.To4().String() + "/32", TypeCIDR
		}
		if cleaned := n.cleanDomain(dom); cleaned != "" {
			return cleaned, TypeDomain
		}
		return "", TypeUnknown
	}

	// Strip trailing inline comments.
	if idx := strings.Index(line, " #"); idx > 0 {
		line = strings.TrimSpace(line[:idx])
	}

	// 5. CIDR notation (IPv4)
	if strings.Contains(line, "/") {
		if ip, ipNet, err := net.ParseCIDR(line); err == nil && ip.To4() != nil {
			return ipNet.String(), TypeCIDR
		}
	}

	// 6. Hosts format or single domain / bare IPv4
	fields := strings.Fields(line)
	var candidate string
	switch {
	case len(fields) >= 2:
		if net.ParseIP(fields[0]) != nil {
			candidate = fields[1]
		} else {
			candidate = fields[0]
		}
	case len(fields) == 1:
		candidate = fields[0]
	default:
		return "", TypeUnknown
	}

	if ip := net.ParseIP(candidate); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return ip4.String() + "/32", TypeCIDR
		}
		return "", TypeUnknown
	}

	if cleaned := n.cleanDomain(candidate); cleaned != "" {
		return cleaned, TypeDomain
	}
	return "", TypeUnknown
}

func (n *Normalizer) cleanDomain(d string) string {
	if idx := strings.Index(d, "://"); idx != -1 {
		d = d[idx+3:]
	}
	d = strings.TrimPrefix(d, "*.")
	if idx := strings.IndexAny(d, ":/"); idx != -1 {
		d = d[:idx]
	}
	d = strings.ToLower(strings.TrimRight(d, "."))
	if d == "" || strings.HasPrefix(d, ".") || strings.Contains(d, "..") || net.ParseIP(d) != nil {
		return ""
	}
	ascii, err := n.profile.ToASCII(d)
	if err != nil {
		return ""
	}
	if strings.HasPrefix(ascii, ".") || strings.HasSuffix(ascii, ".") || strings.Contains(ascii, "..") {
		return ""
	}
	if strings.Contains(ascii, ".") && len(ascii) >= 3 && len(ascii) <= 255 {
		return ascii
	}
	return ""
}
