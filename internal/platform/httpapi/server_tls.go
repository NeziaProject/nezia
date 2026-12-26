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
		tlsCfg.MinVersion = tls.VersionTLS12
		ln, lErr := tls.Listen("tcp", ":443", tlsCfg)
		if lErr != nil {
			return fmt.Errorf("listen acme :443: %w", lErr)
		}
		handler := s.Handler()
		if s.cfg.PublicSubOnly {
			handler = s.publicSubOnlyMiddleware(handler)
		}
		start("public-acme", ln, handler)

		// Best-effort :80 listener for ACME HTTP-01 challenge + 301 HTTP->HTTPS redirect.
		// If :80 is unavailable, TLS-ALPN-01 on :443 continues working seamlessly.
		if ln80, err80 := lc.Listen(ctx, "tcp", ":80"); err80 == nil {
			start("public-acme-http", ln80, mgr.HTTPHandler(nil))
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
		host, _, _ := net.SplitHostPort(s.cfg.MTLSAddr)
		sans := []string{"127.0.0.1"}
		if host != "" {
			sans = append(sans, host)
		}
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
// public_sub_only=true: public internet clients may only access /sub/* and health
// probes, while private/VPN/loopback clients retain full Admin WebUI access.
func (s *Server) publicSubOnlyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicSubAllowedPath(r.URL.Path) || isPrivateOrLoopbackRemote(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func isPublicSubAllowedPath(p string) bool {
	return p == "/health" || p == "/api/v1/health" || strings.HasPrefix(p, "/sub/") || strings.HasPrefix(p, "/invite/")
}

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

func isPrivateOrLoopbackRemote(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || cgnatPrefix.Contains(addr)
}
