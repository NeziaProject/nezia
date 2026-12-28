// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package httpapi implements Nezia 2.0's built-in HTTP/HTTPS/ACME/mTLS/Unix server,
// REST API, SSE stream, /sub/<token> delivery, and /agent/v1 control-plane endpoints.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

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
	LoopbackAddr        string // Default 127.0.0.1:8000 (emergency ssh -L / nezia-helper)
	UnixSocketPath      string // Optional privilege-separated /agent/v1 socket for local nezia-agent
	VPNGatewayAddr      string // Optional VPN-First HTTPS bind (e.g. 10.8.1.1:443)
	PublicDomain        string // Optional Let's Encrypt ACME domain
	PublicDomainFromEnv bool   // True when PublicDomain was pinned via NEZIA_DOMAIN/-domain
	PublicSubOnly       bool   // Restrict public :443 to /sub/* + health (admin VPN/loopback only)
	MTLSAddr            string // Optional On-Demand Fleet mTLS bind (e.g. :8443)
	MTLSAddrFromEnv     bool   // True when MTLSAddr was pinned via NEZIA_MTLS_ADDR/-mtls-addr
	CertCacheDir        string
	DataDir             string
	PKIDir              string
	BackupDir           string
	SecureCookie        bool
	ServiceToken        string
	AllowPrivateSSH     bool
	SSHInstallURL       string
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
	probeCache    *probeULMCache
	s3Mu          sync.Mutex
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
		c.LoopbackAddr = "127.0.0.1:8000"
	}
	if c.BackupDir == "" {
		c.BackupDir = "/var/lib/nezia/backups"
	}
	if bus == nil {
		bus = plugins.NewBus()
	}
	cpID, _ := auth.RandomToken(16)
	return &Server{
		cfg:    c,
		store:  st,
		sealer: sealer,
		fleet: &fleet.Service{
			Store:        st,
			Sealer:       sealer,
			Bus:          bus,
			CPInstanceID: cpID,
			MTLSAddr:     c.MTLSAddr,
			PublicDomain: c.PublicDomain,
		},
		delivery:   &delivery.Service{Store: st},
		bus:        bus,
		pki:        &pki.Manager{Dir: c.PKIDir},
		log:        log,
		limiter:    newRateLimiter(),
		updates:    newUpdateCache(),
		probeCache: newProbeULMCache(c.DataDir),
	}
}

// SetBotReloadHook registers a callback invoked when Telegram bot settings change via API.
func (s *Server) SetBotReloadHook(fn func(ctx context.Context)) { s.onBotCfg = fn }

// SetBotStatusProvider registers a read-only status callback for GET /api/v1/bot/status.
func (s *Server) SetBotStatusProvider(fn func() BotStatus) { s.botStatus = fn }

// SetPeerDeliverHook registers an optional Telegram delivery callback invoked on peer transfer.
func (s *Server) SetPeerDeliverHook(fn func(ctx context.Context, peer *domain.Peer, target *domain.User)) {
	s.onPeerDeliver = fn
}

// Handler returns the main WebUI + REST API + /sub + /agent/v1 HTTP handler.
func (s *Server) Handler() http.Handler { return s.buildHandler(true) }

// PublicHandler serves WebUI + REST API + /sub + /invite WITHOUT /agent/v1/* for public :443 (H-26).
func (s *Server) PublicHandler() http.Handler { return s.buildHandler(false) }

func (s *Server) buildHandler(includeAgent bool) http.Handler {
	mux := http.NewServeMux()
	s.registerAuthRoutes(mux)
	s.registerNodeRoutes(mux)
	s.registerPeerRoutes(mux)
	s.registerDeliveryRoutes(mux)
	s.registerAdminRoutes(mux)
	if includeAgent {
		s.registerAgentRoutes(mux)
	}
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
	var (
		srvMu   sync.Mutex
		servers []*http.Server
		wg      sync.WaitGroup
	)
	errCh := make(chan error, 5)

	start := func(name string, ln net.Listener, h http.Handler) {
		srv := &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       15 * time.Second,
			IdleTimeout:       90 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
		if name == "agent-unix" || name == "fleet-mtls" || name == "public-acme-http" {
			srv.WriteTimeout = 30 * time.Second
		}
		srvMu.Lock()
		servers = append(servers, srv)
		srvMu.Unlock()
		wg.Go(func() {
			if s.log != nil {
				s.log.Info("listener started", "contour", name, "addr", ln.Addr().String())
			}
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("%s listener: %w", name, err)
			}
		})
	}

	if s.cfg.MTLSAddr != "" && s.cfg.PKIDir != "" {
		nextLoop, nextMTLS, shifted := resolveListenerOverlap(s.cfg.LoopbackAddr, s.cfg.MTLSAddr, detectLocalHostPublicIPs())
		if shifted {
			if s.log != nil {
				s.log.Warn("resolved loopback/fleet-mtls port overlap", "loopback", nextLoop, "mtls", nextMTLS)
			}
			s.cfg.LoopbackAddr = nextLoop
			s.cfg.MTLSAddr = nextMTLS
			s.fleet.SetMTLSAddr(nextMTLS)
		}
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

	if err := s.startTLSListeners(ctx, start); err != nil {
		return err
	}

	cleanupCPID := s.publishCPInstanceID()
	defer cleanupCPID()
	s.fleet.ReconcileCompletedCPUpgrade(ctx)
	go s.fleet.RunWatchdog(ctx, 30*time.Second)
	go s.runReleaseNotifier(ctx)
	go s.runS3BackupLoop(ctx)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errCh:
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srvMu.Lock()
	snap := append([]*http.Server(nil), servers...)
	srvMu.Unlock()
	for _, srv := range snap {
		_ = srv.Shutdown(shutCtx)
	}
	wg.Wait()
	return runErr
}
