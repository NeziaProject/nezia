// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package httpapi implements Nezia 2.0's built-in HTTP/HTTPS/ACME/mTLS/Unix server,
// REST API, SSE stream, /sub/<token> delivery, and /agent/v1 control-plane endpoints.
package httpapi

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/delivery"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/pki"
)

// Config configures the multi-contour built-in HTTP/TLS listeners (ADR-0011).
type Config struct {
	LoopbackAddr    string // Default 127.0.0.1:8443 (emergency ssh -L / nezia-helper)
	UnixSocketPath  string // Optional privilege-separated /agent/v1 socket for local nezia-agent
	VPNGatewayAddr  string // Optional VPN-First HTTPS bind (e.g. 10.8.1.1:443)
	PublicDomain    string // Optional Let's Encrypt ACME domain
	MTLSAddr        string // Optional On-Demand Fleet mTLS bind (e.g. :8443)
	CertCacheDir    string
	DataDir         string
	PKIDir          string
	BackupDir       string
	SecureCookie    bool
	ServiceToken    string
	AllowPrivateSSH bool
	SSHInstallURL   string
}

// BotStatus exposes runtime Telegram bot health for WebUI Settings without leaking tokens.
type BotStatus struct {
	Enabled     bool       `json:"enabled"`
	Running     bool       `json:"running"`
	BotUsername string     `json:"bot_username,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
}

// Server owns all HTTP handlers, security middleware, and listener lifecycles.
type Server struct {
	cfg           Config
	store         store.Store
	sealer        *auth.Sealer
	fleet         *fleet.Service
	delivery      *delivery.Service
	bus           *plugins.Bus
	pki           *pki.Manager
	log           *slog.Logger
	limiter       *rateLimiter
	updates       *updateCache
	onBotCfg      func(ctx context.Context)
	botStatus     func() BotStatus
	onPeerDeliver func(ctx context.Context, peer *domain.Peer, target *domain.User)
	onRestart     func()
}

// New constructs a Server wired to core services and storage.
func New(cfg *Config, st store.Store, sealer *auth.Sealer, bus *plugins.Bus, log *slog.Logger) *Server {
	var c Config
	if cfg != nil {
		c = *cfg
	}
	if c.LoopbackAddr == "" {
		c.LoopbackAddr = "127.0.0.1:8443"
	}
	if c.BackupDir == "" {
		c.BackupDir = "/var/lib/nezia/backups"
	}
	if bus == nil {
		bus = plugins.NewBus()
	}
	return &Server{
		cfg:      c,
		store:    st,
		sealer:   sealer,
		fleet:    &fleet.Service{Store: st, Bus: bus},
		delivery: &delivery.Service{Store: st},
		bus:      bus,
		pki:      &pki.Manager{Dir: c.PKIDir},
		log:      log,
		limiter:  newRateLimiter(),
		updates:  newUpdateCache(),
	}
}

// SetBotReloadHook registers a callback invoked when Telegram bot settings change via API.
func (s *Server) SetBotReloadHook(fn func(ctx context.Context)) {
	s.onBotCfg = fn
}

// SetBotStatusProvider registers a read-only status callback for GET /api/v1/bot/status.
func (s *Server) SetBotStatusProvider(fn func() BotStatus) {
	s.botStatus = fn
}

// SetPeerDeliverHook registers an optional Telegram delivery callback invoked on peer transfer.
func (s *Server) SetPeerDeliverHook(fn func(ctx context.Context, peer *domain.Peer, target *domain.User)) {
	s.onPeerDeliver = fn
}

// Handler returns the main WebUI + REST API + /sub + /agent/v1 HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.registerAuthRoutes(mux)
	s.registerNodeRoutes(mux)
	s.registerPeerRoutes(mux)
	s.registerDeliveryRoutes(mux)
	s.registerAdminRoutes(mux)
	s.registerAgentRoutes(mux)
	s.registerSSERoutes(mux)
	s.registerSPARoutes(mux)
	return s.withSecurityHeaders(s.withCorrelation(mux))
}

// AgentHandler returns a strictly scoped handler serving ONLY /agent/v1/* (Unix socket & mTLS :8443).
func (s *Server) AgentHandler() http.Handler {
	mux := http.NewServeMux()
	s.registerAgentRoutes(mux)
	return s.withCorrelation(mux)
}

// Run starts all configured listeners concurrently and shuts them down cleanly on ctx cancel.
func (s *Server) Run(ctx context.Context) error {
	var servers []*http.Server
	var wg sync.WaitGroup
	errCh := make(chan error, 5)

	start := func(name string, ln net.Listener, h http.Handler) {
		srv := &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       90 * time.Second,
		}
		servers = append(servers, srv)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.log != nil {
				s.log.Info("listener started", "contour", name, "addr", ln.Addr().String())
			}
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("%s listener: %w", name, err)
			}
		}()
	}

	// 1. Always-on loopback listener (ssh -L & nezia-helper)
	var lc net.ListenConfig
	loopLn, err := lc.Listen(ctx, "tcp", s.cfg.LoopbackAddr)
	if err != nil {
		return fmt.Errorf("listen loopback %s: %w", s.cfg.LoopbackAddr, err)
	}
	start("loopback", loopLn, s.Handler())

	// 2. Privilege-separated Unix socket strictly for local nezia-agent (/agent/v1 only)
	if s.cfg.UnixSocketPath != "" {
		if mkErr := os.MkdirAll(filepath.Dir(s.cfg.UnixSocketPath), 0o750); mkErr != nil {
			return fmt.Errorf("mkdir unix socket dir: %w", mkErr)
		}
		_ = os.Remove(s.cfg.UnixSocketPath)
		uLn, uErr := lc.Listen(ctx, "unix", s.cfg.UnixSocketPath)
		if uErr != nil {
			return fmt.Errorf("listen unix %s: %w", s.cfg.UnixSocketPath, uErr)
		}
		_ = os.Chmod(s.cfg.UnixSocketPath, 0o660)
		start("agent-unix", uLn, s.AgentHandler())
	}

	// 3. Opt-in Public Domain (ACME Let's Encrypt) OR VPN-First internal TLS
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
		start("public-acme", ln, s.Handler())
	} else if s.cfg.VPNGatewayAddr != "" && s.cfg.PKIDir != "" {
		host, _, _ := net.SplitHostPort(s.cfg.VPNGatewayAddr)
		tlsCfg, fp, tErr := s.pki.ServerTLSConfig("nezia-vpn", []string{host, "127.0.0.1", "localhost"}, false)
		if tErr != nil {
			return fmt.Errorf("init vpn-first tls: %w", tErr)
		}
		ln, lErr := tls.Listen("tcp", s.cfg.VPNGatewayAddr, tlsCfg)
		if lErr != nil {
			return fmt.Errorf("listen vpn-first %s: %w", s.cfg.VPNGatewayAddr, lErr)
		}
		if s.log != nil {
			s.log.Info("vpn-first tls ready", "addr", s.cfg.VPNGatewayAddr, "sha256_fp", fp)
		}
		start("vpn-first", ln, s.Handler())
	}

	// 4. On-Demand Fleet mTLS listener (:8443, /agent/v1 only)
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

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errCh:
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(shutCtx)
	}
	wg.Wait()
	return runErr
}
