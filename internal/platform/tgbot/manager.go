// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-telegram/bot"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/delivery"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

// Manager owns the live lifecycle of the optional built-in Telegram bot.
type Manager struct {
	store           store.Store
	sealer          *auth.Sealer
	fleet           *fleet.Service
	delivery        *delivery.Service
	bus             *plugins.Bus
	log             *slog.Logger
	serverURL       string
	httpClient      *http.Client
	pollTimeout     time.Duration
	dataDir         string
	backupDir       string
	states          *stateStore
	s3Upload        S3UploadFunc
	updatesProvider UpdatesProviderFunc
	cpUpgrade       CPUpgradeFunc

	alertMu   sync.Mutex
	lastAlert map[string]time.Time
	reloadMu  sync.Mutex

	mu          sync.Mutex
	baseCtx     context.Context
	cfg         RuntimeConfig
	active      *bot.Bot
	cancel      context.CancelFunc
	done        chan struct{}
	botUsername string
	lastError   string
	startedAt   *time.Time
	alertDone   chan struct{}
}

// NewManager creates a Telegram bot lifecycle Manager wired to core Nezia services.
func NewManager(st store.Store, sealer *auth.Sealer, fl *fleet.Service, del *delivery.Service, bus *plugins.Bus, log *slog.Logger, opts ...Option) *Manager {
	if fl == nil {
		fl = &fleet.Service{Store: st, Bus: bus}
	}
	if del == nil {
		del = &delivery.Service{Store: st}
	}
	m := &Manager{
		store: st, sealer: sealer, fleet: fl, delivery: del, bus: bus, log: log,
		pollTimeout: 25 * time.Second, states: newStateStore(), lastAlert: make(map[string]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

// Start binds Manager to ctx, launches the fleet alert subscriber, and loads initial settings.
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	m.baseCtx = ctx
	m.alertDone = make(chan struct{})
	alertDone := m.alertDone
	m.mu.Unlock()

	if m.bus != nil {
		ch, unsub := m.bus.Subscribe(64)
		go func() {
			defer close(alertDone)
			defer unsub()
			m.consumeAlertEvents(ctx, ch)
		}()
	} else {
		close(alertDone)
	}
	go m.runBackupLoop(ctx)
	go func() {
		<-ctx.Done()
		m.Stop()
	}()
	m.Reload(ctx)
}

// Reload re-reads Telegram settings from SQLite and starts, restarts, or stops the bot live.
func (m *Manager) Reload(ctx context.Context) {
	// Serialize Reload/Stop so concurrent reloads never leave orphaned polling goroutines -> HTTP 409 (H-30).
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	loadCtx, cancelLoad := context.WithTimeout(ctx, 5*time.Second)
	defer cancelLoad()

	cfg, err := LoadConfig(loadCtx, m.store, m.sealer)
	if err != nil {
		m.setError(RedactToken(err.Error(), ""))
		m.logWarn("load telegram bot config failed", logger.KeyError, RedactToken(err.Error(), ""))
		return
	}

	m.mu.Lock()
	if m.active != nil && m.cfg.Fingerprint == cfg.Fingerprint {
		m.mu.Unlock()
		return
	}
	baseCtx := m.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	oldCancel, oldDone := m.detachLocked()
	m.cfg = cfg
	m.mu.Unlock()

	waitStop(oldCancel, oldDone)

	if !cfg.Enabled || cfg.Token == "" {
		m.mu.Lock()
		if cfg.Enabled && cfg.Token == "" {
			m.lastError = "bot token is not configured"
		} else {
			m.lastError = ""
		}
		m.mu.Unlock()
		m.logInfo("telegram bot inactive", "enabled", cfg.Enabled)
		return
	}

	if baseCtx.Err() != nil {
		return
	}
	m.startInstance(baseCtx, &cfg)
}

func (m *Manager) startInstance(baseCtx context.Context, cfg *RuntimeConfig) {
	tok := cfg.Token
	opts := []bot.Option{
		bot.WithSkipGetMe(),
		bot.WithDefaultHandler(m.handleUpdate),
		bot.WithErrorsHandler(func(err error) {
			if err == nil {
				return
			}
			redacted := RedactToken(err.Error(), tok)
			m.logWarn("telegram polling error", logger.KeyError, redacted)
		}),
	}
	if m.serverURL != "" {
		opts = append(opts, bot.WithServerURL(m.serverURL))
	}
	if m.httpClient != nil {
		opts = append(opts, bot.WithHTTPClient(m.pollTimeout, m.httpClient))
	}

	b, err := bot.New(tok, opts...)
	if err != nil {
		msg := RedactToken(err.Error(), tok)
		m.setError(msg)
		m.logWarn("initialize telegram bot failed", logger.KeyError, msg)
		return
	}

	meCtx, cancelMe := context.WithTimeout(baseCtx, 8*time.Second)
	me, err := b.GetMe(meCtx)
	cancelMe()
	if err != nil {
		msg := RedactToken(err.Error(), tok)
		m.setError(msg)
		m.logWarn("telegram getMe verification failed", logger.KeyError, msg)
		return
	}

	botCtx, cancelBot := context.WithCancel(baseCtx)
	done := make(chan struct{})
	now := time.Now().UTC()

	m.mu.Lock()
	m.active, m.cancel, m.done = b, cancelBot, done
	m.botUsername, m.lastError, m.startedAt = me.Username, "", &now
	m.mu.Unlock()

	go m.syncBotProfile(botCtx, b, cfg)
	go func() {
		defer close(done)
		b.Start(botCtx)
	}()
	m.logInfo("telegram bot started", "username", me.Username)
}

// Stop terminates any running polling goroutine cleanly.
func (m *Manager) Stop() {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	m.mu.Lock()
	oldCancel, oldDone := m.detachLocked()
	m.mu.Unlock()
	waitStop(oldCancel, oldDone)
}

// Status returns a snapshot of the bot's runtime state without exposing secrets.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Status{
		Enabled: m.cfg.Enabled, Running: m.active != nil,
		BotUsername: m.botUsername, LastError: m.lastError, StartedAt: m.startedAt,
	}
}

func (m *Manager) detachLocked() (cancel context.CancelFunc, done chan struct{}) {
	cancel, done = m.cancel, m.done
	m.active, m.cancel, m.done, m.botUsername, m.startedAt = nil, nil, nil, "", nil
	return cancel, done
}

func (m *Manager) setError(msg string) {
	m.mu.Lock()
	m.lastError = msg
	m.mu.Unlock()
}

func (m *Manager) getActive() (*bot.Bot, RuntimeConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active, m.cfg
}
