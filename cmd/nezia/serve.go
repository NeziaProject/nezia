// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/httpapi"
	"github.com/NeziaProject/nezia/internal/platform/logger"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
	"github.com/NeziaProject/nezia/internal/platform/tgbot"
)

func runServe(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("NEZIA_DATA_DIR", "/var/lib/nezia"), "Persistent data directory")
	loopback := fs.String("loopback", envOr("NEZIA_LOOPBACK_ADDR", "127.0.0.1:8000"), "Loopback HTTP listen address")
	unixSock := fs.String("agent-sock", envOr("NEZIA_AGENT_SOCK", ""), "Unix socket for privilege-separated local agent")
	vpnAddr := fs.String("vpn-addr", os.Getenv("NEZIA_VPN_ADDR"), "VPN-First HTTPS listen address (e.g. 10.8.1.1:443)")
	domainName := fs.String("domain", os.Getenv("NEZIA_DOMAIN"), "Optional public domain for Let's Encrypt ACME")
	mtlsAddr := fs.String("mtls-addr", os.Getenv("NEZIA_MTLS_ADDR"), "Optional Fleet mTLS listen address (e.g. :8443)")
	logLevel := fs.String("log-level", envOr("NEZIA_LOG_LEVEL", "info"), "Log level (debug|info|warn|error)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	log := logger.New(stderr, *logLevel, "nezia-serve")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, sealer, err := openState(ctx, *dataDir)
	if err != nil {
		log.Error("initialize control plane state failed", logger.KeyError, err)
		return 1
	}
	defer func() { _ = db.Close() }()

	effectiveDomain := strings.TrimSpace(*domainName)
	domainFromEnv := effectiveDomain != ""
	if !domainFromEnv {
		if st, sErr := db.GetSetting(ctx, "public_domain"); sErr == nil && st != nil {
			effectiveDomain = strings.TrimSpace(st.Value)
		}
	}
	publicSubOnly := false
	if st, sErr := db.GetSetting(ctx, "public_sub_only"); sErr == nil && st != nil {
		publicSubOnly = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	effectiveMTLS := strings.TrimSpace(*mtlsAddr)
	mtlsFromEnv := effectiveMTLS != ""
	if !mtlsFromEnv {
		if st, sErr := db.GetSetting(ctx, fleet.SettingFleetMTLSAddr); sErr == nil && st != nil {
			effectiveMTLS = strings.TrimSpace(st.Value)
		}
	}

	bus := plugins.NewBus()
	srv := httpapi.New(&httpapi.Config{
		LoopbackAddr:        *loopback,
		UnixSocketPath:      *unixSock,
		VPNGatewayAddr:      *vpnAddr,
		PublicDomain:        effectiveDomain,
		PublicDomainFromEnv: domainFromEnv,
		PublicSubOnly:       publicSubOnly,
		MTLSAddr:            effectiveMTLS,
		MTLSAddrFromEnv:     mtlsFromEnv,
		DataDir:             *dataDir,
		CertCacheDir:        filepath.Join(*dataDir, "certs"),
		PKIDir:              filepath.Join(*dataDir, "pki"),
		BackupDir:           filepath.Join(*dataDir, "backups"),
		SecureCookie:        effectiveDomain != "" || *vpnAddr != "",
		ServiceToken:        os.Getenv("NEZIA_SERVICE_TOKEN"),
	}, db, sealer, bus, log)

	var restartRequested atomic.Bool
	botMgr := tgbot.NewManager(
		db, sealer, nil, nil, bus, log,
		tgbot.WithBackupDirs(*dataDir, filepath.Join(*dataDir, "backups")),
		tgbot.WithS3UploadHook(func(c context.Context) (*tgbot.S3UploadSummary, error) {
			res, err := srv.TriggerS3BackupNow(c)
			if err != nil {
				return nil, err
			}
			return &tgbot.S3UploadSummary{
				Key: res.Key, Filename: res.Filename, SizeBytes: res.SizeBytes,
				Encrypted: res.Encrypted, Pruned: res.Pruned,
			}, nil
		}),
		tgbot.WithUpdatesProvider(func(c context.Context, force bool) (*tgbot.UpdatesSummary, error) {
			info, err := srv.GetUpdatesSummary(c, force)
			if err != nil {
				return nil, err
			}
			return &tgbot.UpdatesSummary{
				CurrentVersion: info.CurrentVersion, LatestVersion: info.LatestVersion,
				UpdateAvailable: info.UpdateAvailable, CanOTA: info.CanOTA,
				OTANodeName: info.OTANodeName, UpgradePending: info.UpgradePending,
				UpgradeError: info.UpgradeError, ReleaseURL: info.ReleaseURL, Status: info.Status,
			}, nil
		}),
		tgbot.WithCPUpgradeHook(func(c context.Context, targetVer, actorID string) (*tgbot.CPUpgradeResult, error) {
			res, err := srv.QueueControlPlaneOTA(c, targetVer, actorID, "bot")
			if err != nil {
				return nil, err
			}
			return &tgbot.CPUpgradeResult{
				NodeID: res.NodeID, NodeName: res.NodeName,
				TargetVersion: res.TargetVersion, Generation: res.Generation,
			}, nil
		}),
	)
	srv.SetBotReloadHook(botMgr.Reload)
	srv.SetPeerDeliverHook(botMgr.NotifyPeerTransferred)
	srv.SetRestartHook(func() {
		restartRequested.Store(true)
		stop()
	})
	srv.SetBotStatusProvider(func() httpapi.BotStatus {
		st := botMgr.Status()
		return httpapi.BotStatus{
			Enabled:     st.Enabled,
			Running:     st.Running,
			BotUsername: st.BotUsername,
			LastError:   st.LastError,
			StartedAt:   st.StartedAt,
		}
	})
	botMgr.Start(ctx)
	defer botMgr.Stop()

	if err := srv.Run(ctx); err != nil {
		log.Error("control plane exited with error", logger.KeyError, err)
		return 1
	}
	if restartRequested.Load() {
		log.Info("exiting with EX_TEMPFAIL (75) so systemd Restart=on-failure relaunches control plane")
		return 75
	}
	return 0
}

func runSetupToken(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia setup-token", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envOr("NEZIA_DATA_DIR", "/var/lib/nezia"), "Persistent data directory")
	ttlMin := fs.Int("ttl", 30, "Setup token lifetime in minutes")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, _, err := openState(ctx, *dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "open state: %v\n", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	rawTok, err := auth.RandomToken(32)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "generate token: %v\n", err)
		return 1
	}
	exp := time.Now().UTC().Add(time.Duration(*ttlMin) * time.Minute)
	if err := db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: auth.HashToken(rawTok),
		ExpiresAt: exp,
	}); err != nil {
		_, _ = fmt.Fprintf(stderr, "store setup token: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "One-time setup path (expires %s):\n/setup?token=%s\n", exp.Format(time.RFC3339), rawTok)
	return 0
}

func openState(ctx context.Context, dataDir string) (*sqlite.DB, *auth.Sealer, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, nil, fmt.Errorf("create data dir: %w", err)
	}
	keyPath := filepath.Join(dataDir, "master.key")
	keyBytes, err := loadOrCreateMasterKey(keyPath)
	if err != nil {
		return nil, nil, err
	}
	sealer, err := auth.NewSealer(keyBytes)
	if err != nil {
		return nil, nil, err
	}
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return nil, nil, err
	}
	return db, sealer, nil
}

func loadOrCreateMasterKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured dataDir/master.key
	if err == nil {
		key, decErr := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || len(key) != auth.MasterKeySize {
			return nil, fmt.Errorf("corrupted master key at %s (refusing to overwrite)", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read master key %s (refusing to overwrite): %w", path, err)
	}
	key, err := auth.GenerateMasterKey()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // fail-closed atomic creation
	if err != nil {
		return nil, fmt.Errorf("create master key %s: %w", path, err)
	}
	if _, wErr := f.WriteString(base64.RawStdEncoding.EncodeToString(key) + "\n"); wErr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write master key: %w", wErr)
	}
	if sErr := f.Sync(); sErr != nil {
		_ = f.Close()
		return nil, fmt.Errorf("sync master key: %w", sErr)
	}
	return key, f.Close()
}
