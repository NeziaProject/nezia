// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

func parseDnsmasqLine(line string) (string, bool) {
	lower := strings.ToLower(line)
	for _, pref := range []string{"address=/", "ipset=/", "server=/", "nftset=/"} {
		if strings.HasPrefix(lower, pref) {
			rest := line[len(pref):]
			if slash := strings.IndexByte(rest, '/'); slash > 0 {
				return strings.TrimPrefix(rest[:slash], "."), true
			}
			return strings.TrimPrefix(rest, "."), true
		}
	}
	return "", false
}

func (n *Normalizer) parseRulePrefixLine(line string) (string, ContentType, bool) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(line, "- "))
	trimmed = strings.Trim(trimmed, `"'`)
	lower := strings.ToLower(trimmed)

	if strings.HasPrefix(lower, "domain-suffix,") || strings.HasPrefix(lower, "domain,") {
		parts := strings.Split(trimmed, ",")
		if len(parts) >= 2 {
			if cleaned := n.cleanDomain(strings.TrimSpace(parts[1])); cleaned != "" {
				return cleaned, TypeDomain, true
			}
		}
		return "", TypeUnknown, true
	}
	if strings.HasPrefix(lower, "ip-cidr,") {
		parts := strings.Split(trimmed, ",")
		if len(parts) >= 2 {
			if ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(parts[1])); err == nil && ip.To4() != nil && isSafeRouteCIDR(ipNet) {
				return ipNet.String(), TypeCIDR, true
			}
		}
		return "", TypeUnknown, true
	}
	for _, pref := range []string{"domain:", "full:", "geosite:"} {
		if strings.HasPrefix(lower, pref) {
			val := strings.Fields(trimmed[len(pref):])
			if len(val) > 0 {
				if cleaned := n.cleanDomain(val[0]); cleaned != "" {
					return cleaned, TypeDomain, true
				}
			}
			return "", TypeUnknown, true
		}
	}
	if strings.HasPrefix(lower, "ip-cidr:") {
		val := strings.Fields(trimmed[len("ip-cidr:"):])
		if len(val) > 0 {
			if ip, ipNet, err := net.ParseCIDR(val[0]); err == nil && ip.To4() != nil && isSafeRouteCIDR(ipNet) {
				return ipNet.String(), TypeCIDR, true
			}
		}
		return "", TypeUnknown, true
	}
	return "", TypeUnknown, false
}

// parseSafeIPv4CIDR parses an IPv4 CIDR or bare IPv4 literal and rejects catch-all,
// loopback, link-local, multicast, and broadcast ranges (H-28, M-14).
func parseSafeIPv4CIDR(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "/") {
		ip, ipNet, err := net.ParseCIDR(s)
		if err != nil || ip.To4() == nil || !isSafeRouteCIDR(ipNet) {
			return "", false
		}
		return ipNet.String(), true
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return "", false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return "", false
	}
	_, ipNet, err := net.ParseCIDR(ip4.String() + "/32")
	if err != nil || !isSafeRouteCIDR(ipNet) {
		return "", false
	}
	return ipNet.String(), true
}

// isSafeRouteCIDR rejects catch-all, loopback, link-local, multicast, and broadcast ranges
// so a malformed external ULM list can never hijack default routing or localhost (H-28, M-14).
func isSafeRouteCIDR(ipNet *net.IPNet) bool {
	if ipNet == nil {
		return false
	}
	ones, bits := ipNet.Mask.Size()
	if bits != 32 || ones < 8 {
		return false
	}
	ip4 := ipNet.IP.To4()
	if ip4 == nil {
		return false
	}
	a, ok := netip.AddrFromSlice(ip4)
	if !ok {
		return false
	}
	if a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	// Reject 0.0.0.0/8 ("this network") and 240.0.0.0/4 (reserved/broadcast).
	return ip4[0] != 0 && ip4[0] < 240
}

func parseJSONHostnameLine(line string) (string, bool) {
	for _, key := range []string{`"hostname"`, `"domain"`, `"ip"`} {
		_, after, ok := strings.Cut(line, key)
		if !ok {
			continue
		}
		_, afterColon, hasColon := strings.Cut(after, ":")
		if !hasColon {
			continue
		}
		rest := strings.TrimSpace(afterColon)
		if !strings.HasPrefix(rest, `"`) {
			continue
		}
		rest = rest[1:]
		end := strings.IndexByte(rest, '"')
		if end <= 0 {
			continue
		}
		return rest[:end], true
	}
	return "", false
}

// NormalizeListURL converts GitHub blob/tree UI links into raw.githubusercontent.com URLs.
func NormalizeListURL(raw string) string {
	u := strings.TrimSpace(raw)
	const ghPrefix = "https://github.com/"
	if !strings.HasPrefix(u, ghPrefix) {
		return u
	}
	rest := strings.TrimPrefix(u, ghPrefix)
	parts := strings.Split(rest, "/")
	if len(parts) >= 5 && (parts[2] == "blob" || parts[2] == "raw") {
		return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
	}
	return u
}

// ValidateExternalURL enforces HTTPS-only external list URLs and blocks loopback/RFC1918 literals.
func ValidateExternalURL(raw string) (string, error) {
	norm := NormalizeListURL(raw)
	if norm == "" || strings.ContainsAny(norm, " \t\r\n") {
		return "", fmt.Errorf("invalid list URL %q", raw)
	}
	u, err := url.Parse(norm)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return "", fmt.Errorf("external list URL must use https:// (got %q)", raw)
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", fmt.Errorf("refusing local/internal host %q", host)
	}
	if addr, aErr := netip.ParseAddr(host); aErr == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
			return "", fmt.Errorf("refusing non-public IP literal %q", host)
		}
	}
	return norm, nil
}
