// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"
)

// detectLocalHostPublicIPs inspects local OS network interfaces (with UDP egress fallback)
// so Fleet mTLS SANs and conflict resolution always use live host IPs rather than
// stale rows from a restored nodes table (P0-1).
func detectLocalHostPublicIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		if ips := extractPublicIPs(addrs); len(ips) > 0 {
			return ips
		}
	}
	dialer := &net.Dialer{Timeout: 500 * time.Millisecond}
	if conn, dErr := dialer.DialContext(context.Background(), "udp4", "1.1.1.1:53"); dErr == nil {
		defer func() { _ = conn.Close() }()
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && ua.IP != nil {
			if addr, ok2 := netip.AddrFromSlice(ua.IP); ok2 {
				addr = addr.Unmap()
				if !addr.IsLoopback() && !addr.IsUnspecified() && !addr.IsLinkLocalUnicast() {
					return []string{addr.String()}
				}
			}
		}
	}
	return nil
}

func extractPublicIPs(addrs []net.Addr) []string {
	seen := make(map[string]bool)
	var v4, v6 []string
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		s := addr.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		if addr.Is4() {
			v4 = append(v4, s)
		} else {
			v6 = append(v6, s)
		}
	}
	sort.Strings(v4)
	sort.Strings(v6)
	return append(v4, v6...)
}

func isWildcardHost(h string) bool {
	h = strings.TrimSpace(h)
	return h == "" || h == "0.0.0.0" || h == "::"
}

// resolveListenerOverlap prevents crash-loops when legacy serve.env binds loopback 127.0.0.1:8443
// while Fleet mTLS uses wildcard :8443. Prefers scoping mTLS to localIP:port, otherwise shifts loopback.
func resolveListenerOverlap(loopbackAddr, mtlsAddr string, localIPs []string) (nextLoopback, nextMTLS string, shifted bool) {
	nextLoopback, nextMTLS = loopbackAddr, mtlsAddr
	if strings.TrimSpace(mtlsAddr) == "" || strings.TrimSpace(loopbackAddr) == "" {
		return nextLoopback, nextMTLS, false
	}
	lHost, lPort, err1 := net.SplitHostPort(loopbackAddr)
	mHost, mPort, err2 := net.SplitHostPort(mtlsAddr)
	if err1 != nil || err2 != nil || lPort != mPort {
		return nextLoopback, nextMTLS, false
	}
	if !isWildcardHost(mHost) && !isWildcardHost(lHost) && lHost != mHost {
		return nextLoopback, nextMTLS, false
	}
	if isWildcardHost(mHost) && len(localIPs) > 0 {
		for _, ip := range localIPs {
			if a, err := netip.ParseAddr(ip); err == nil && a.Is4() {
				return nextLoopback, net.JoinHostPort(ip, mPort), true
			}
		}
		return nextLoopback, net.JoinHostPort(localIPs[0], mPort), true
	}
	fallbackPort := "8000"
	if mPort == fallbackPort {
		fallbackPort = "8001"
	}
	return net.JoinHostPort("127.0.0.1", fallbackPort), nextMTLS, true
}
