// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

var domainLabelRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func (s *Server) detectServerPublicIP(ctx context.Context) string {
	if s.cfg.MTLSAddr != "" {
		if h, _, err := net.SplitHostPort(s.cfg.MTLSAddr); err == nil {
			if ip, pErr := netip.ParseAddr(strings.TrimSpace(h)); pErr == nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() {
				return ip.String()
			}
		}
	}
	if localIPs := detectLocalHostPublicIPs(); len(localIPs) > 0 {
		return localIPs[0]
	}
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return ""
	}
	for i := range nodes {
		ep := strings.TrimSpace(nodes[i].Endpoint)
		if h, _, sErr := net.SplitHostPort(ep); sErr == nil {
			ep = h
		}
		if ip, pErr := netip.ParseAddr(ep); pErr == nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() {
			if nodes[i].Role == domain.NodeRoleStandalone || len(nodes) == 1 {
				return ip.String()
			}
		}
	}
	for i := range nodes {
		ep := strings.TrimSpace(nodes[i].Endpoint)
		if h, _, sErr := net.SplitHostPort(ep); sErr == nil {
			ep = h
		}
		if ip, pErr := netip.ParseAddr(ep); pErr == nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() {
			return ip.String()
		}
	}
	return ""
}

func normalizeDomainInput(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.IndexByte(d, '/'); idx >= 0 {
		d = d[:idx]
	}
	if h, _, err := net.SplitHostPort(d); err == nil {
		d = h
	}
	return strings.TrimSuffix(strings.TrimSpace(d), ".")
}

func isValidPublicDomain(d string) bool {
	if len(d) < 4 || len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return false
	}
	if strings.HasSuffix(d, ".local") || strings.HasSuffix(d, ".internal") || strings.HasSuffix(d, ".localhost") {
		return false
	}
	for label := range strings.SplitSeq(d, ".") {
		if !domainLabelRE.MatchString(label) {
			return false
		}
	}
	return true
}

func isSafeSubHost(host string) bool {
	for _, r := range host {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '-' || r == ':' || r == '[' || r == ']'
		if !ok {
			return false
		}
	}
	return true
}

func domainProviderWarnings(d string) []string {
	var warns []string
	for _, bad := range []string{".nip.io", ".sslip.io", ".xip.io"} {
		if strings.HasSuffix(d, bad) {
			warns = append(warns, "Wildcard IP domains ("+bad+") frequently hit Let's Encrypt global rate limits. Prefer deSEC (*.dedyn.io) or DuckDNS (*.duckdns.org).")
		}
	}
	return warns
}

func domainProviderHint(d string) string {
	switch {
	case strings.HasSuffix(d, ".dedyn.io"):
		return "deSEC (PSL-listed, dedicated Let's Encrypt rate limit)"
	case strings.HasSuffix(d, ".duckdns.org"):
		return "DuckDNS (PSL-listed, dedicated Let's Encrypt rate limit)"
	default:
		return ""
	}
}

func inspectCachedAutocert(cacheDir, dom string) (expires time.Time, issuer string, ok bool) {
	if cacheDir == "" || dom == "" || strings.ContainsAny(dom, `/\`) {
		return time.Time{}, "", false
	}
	raw, err := os.ReadFile(filepath.Join(cacheDir, dom)) //nolint:gosec // domain validated as strict FQDN without path separators
	if err != nil {
		return time.Time{}, "", false
	}
	for len(raw) > 0 {
		var blk *pem.Block
		blk, raw = pem.Decode(raw)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		cert, cErr := x509.ParseCertificate(blk.Bytes)
		if cErr == nil && time.Now().Before(cert.NotAfter) {
			return cert.NotAfter.UTC(), cert.Issuer.CommonName, true
		}
	}
	return time.Time{}, "", false
}

func hasCapNetBindService() bool {
	if os.Geteuid() == 0 {
		return true
	}
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if after, ok := strings.CutPrefix(line, "CapEff:"); ok {
			mask, pErr := strconv.ParseUint(strings.TrimSpace(after), 16, 64)
			return pErr == nil && (mask&(1<<10)) != 0
		}
	}
	return false
}
