// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"path"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

type listenerStarter func(name string, ln net.Listener, h http.Handler)

func (s *Server) startTLSListeners(ctx context.Context, start listenerStarter) error {
	var lc net.ListenConfig

	// 3. Opt-in Public Domain (ACME Let's Encrypt) OR VPN-First internal TLS.
	if s.cfg.PublicDomain != "" {
		mgr := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(s.cfg.PublicDomain),
			Cache:      autocert.DirCache(s.cfg.CertCacheDir),
		}
		tlsCfg := mgr.TLSConfig()
		tlsCfg.MinVersion = tls.VersionTLS13
		ln, lErr := tls.Listen("tcp", ":443", tlsCfg)
		if lErr != nil {
			return fmt.Errorf("listen acme :443: %w", lErr)
		}
		handler := s.PublicHandler()
		if s.cfg.PublicSubOnly {
			handler = s.publicSubOnlyMiddleware(handler)
		}
		start("public-acme", ln, handler)

		// Best-effort :80 listener strictly for ACME HTTP-01 + exact-host HTTPS redirect (no open redirect).
		if ln80, err80 := lc.Listen(ctx, "tcp", ":80"); err80 == nil {
			start("public-acme-http", ln80, mgr.HTTPHandler(strictHTTPSRedirectHandler(s.cfg.PublicDomain)))
		} else if s.log != nil {
			s.log.Warn("acme :80 listener skipped (using TLS-ALPN-01 on :443)", "error", err80)
		}
	} else if s.cfg.VPNGatewayAddr != "" && s.cfg.PKIDir != "" {
		host, _, _ := net.SplitHostPort(s.cfg.VPNGatewayAddr)
		tlsCfg, fp, tErr := s.pki.ServerTLSConfig("nezia-vpn", []string{host, "127.0.0.1", "localhost"}, false)
		if tErr != nil {
			return fmt.Errorf("init vpn-first tls: %w", tErr)
		}
		ln, lErr := tls.Listen("tcp", s.cfg.VPNGatewayAddr, tlsCfg)
		if lErr != nil {
			if s.log != nil {
				s.log.Warn("vpn-first address not ready yet, retrying in background", "addr", s.cfg.VPNGatewayAddr, "error", lErr)
			}
			go s.waitVPNFirstListener(ctx, s.cfg.VPNGatewayAddr, tlsCfg, fp, start)
		} else {
			if s.log != nil {
				s.log.Info("vpn-first tls ready", "addr", s.cfg.VPNGatewayAddr, "sha256_fp", fp)
			}
			start("vpn-first", ln, s.Handler())
		}
	}

	// 4. On-Demand Fleet mTLS listener (:8443, /agent/v1 only).
	if s.cfg.MTLSAddr != "" && s.cfg.PKIDir != "" {
		sans := s.buildMTLSSANs()
		tlsCfg, _, tErr := s.pki.ServerTLSConfig("nezia-fleet-mtls", sans, true)
		if tErr != nil {
			return fmt.Errorf("init fleet mtls: %w", tErr)
		}
		ln, lErr := tls.Listen("tcp", s.cfg.MTLSAddr, tlsCfg)
		if lErr != nil {
			return fmt.Errorf("listen fleet mtls %s: %w", s.cfg.MTLSAddr, lErr)
		}
		start("fleet-mtls", ln, s.AgentHandler())
	}
	return nil
}

func (s *Server) buildMTLSSANs() []string {
	return buildMTLSSANsFrom(s.cfg.MTLSAddr, s.cfg.PublicDomain, detectLocalHostPublicIPs())
}

// buildMTLSSANsFrom derives Fleet mTLS server cert SANs strictly from live host addresses
// and configured PublicDomain, never trusting stale rows from the restored nodes table (P0-1).
func buildMTLSSANsFrom(mtlsAddr, publicDomain string, localIPs []string) []string {
	seen := map[string]bool{"127.0.0.1": true}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !isWildcardHost(v) {
			seen[v] = true
		}
	}
	if host, _, err := net.SplitHostPort(mtlsAddr); err == nil {
		add(host)
	}
	add(publicDomain)
	for _, ip := range localIPs {
		add(ip)
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func strictHTTPSRedirectHandler(allowedDomain string) http.Handler {
	want := strings.ToLower(strings.TrimSpace(allowedDomain))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqHost := strings.ToLower(strings.TrimSpace(r.Host))
		if h, _, err := net.SplitHostPort(reqHost); err == nil {
			reqHost = h
		}
		if want == "" || reqHost != want {
			writeStealthNotFound(w)
			return
		}
		cleanPath := path.Clean("/" + strings.TrimLeft(r.URL.Path, "/"))
		target := "https://" + want + cleanPath
		http.Redirect(w, r, target, http.StatusMovedPermanently) //nolint:gosec // redirect host is pinned to configured PublicDomain and path is cleaned
	})
}

func (s *Server) waitVPNFirstListener(ctx context.Context, addr string, tlsCfg *tls.Config, fp string, start listenerStarter) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ln, err := tls.Listen("tcp", addr, tlsCfg)
			if err != nil {
				continue
			}
			if s.log != nil {
				s.log.Info("vpn-first tls ready", "addr", addr, "sha256_fp", fp)
			}
			start("vpn-first", ln, s.Handler())
			return
		}
	}
}

// publicSubOnlyMiddleware enforces Zero-Exposure on the public :443 listener when
// public_sub_only=true: public internet clients may only access exact /sub/{token}
// and /invite/{code} routes; all other paths return an identical stealth 404.
func (s *Server) publicSubOnlyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicSubAllowedPath(r.URL.Path) || isDirectPrivateAdminRemote(r) {
			next.ServeHTTP(w, r)
			return
		}
		writeStealthNotFound(w)
	})
}

func writeStealthNotFound(w http.ResponseWriter) {
	// Strip middleware security/correlation headers so /sub/fake and /random return byte-identical 404s (M-25).
	for _, h := range []string{
		"X-Correlation-ID", "X-Robots-Tag", "Content-Security-Policy",
		"X-Frame-Options", "Referrer-Policy", "Permissions-Policy", "Strict-Transport-Security",
	} {
		w.Header().Del(h)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("404 page not found\n"))
}

func isPublicSubAllowedPath(p string) bool {
	if p == "" || strings.Contains(p, "..") || path.Clean(p) != p {
		return false
	}
	if rest, ok := strings.CutPrefix(p, "/sub/"); ok && rest != "" {
		if !strings.Contains(rest, "/") {
			return true
		}
		tok, suf, hasSlash := strings.Cut(rest, "/")
		return hasSlash && tok != "" && suf == "conf"
	}
	if rest, ok := strings.CutPrefix(p, "/invite/"); ok && rest != "" {
		return !strings.Contains(rest, "/")
	}
	return false
}

func isDirectPrivateAdminRemote(r *http.Request) bool {
	// Refuse private-IP bypass when request traversed a reverse proxy (prevents Caddy/Nginx/CF bypass).
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Real-IP") != "" {
		return false
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}
