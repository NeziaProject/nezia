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
				return rest[:slash], true
			}
			return rest, true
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
			if ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(parts[1])); err == nil && ip.To4() != nil {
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
			if ip, ipNet, err := net.ParseCIDR(val[0]); err == nil && ip.To4() != nil {
				return ipNet.String(), TypeCIDR, true
			}
		}
		return "", TypeUnknown, true
	}
	return "", TypeUnknown, false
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
