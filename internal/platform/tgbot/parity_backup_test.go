// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
	"github.com/NeziaProject/nezia/internal/platform/tgbot"
)

func TestBotAdminFleetPeerOpsQRAndScheduledEncryptedBackup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dataDir := t.TempDir()
	backupDir := filepath.Join(dataDir, "backups")
	if err := os.WriteFile(filepath.Join(dataDir, "master.key"), []byte("dGVzdG1hc3RlcmtleTMyYnl0ZXNsb25nMTIzNDU2Nzg="), 0o600); err != nil {
		t.Fatalf("write master.key: %v", err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, _ := auth.GenerateMasterKey()
	sealer, _ := auth.NewSealer(key)
	fake := newFakeTGAPI(t)

	sealedTok, _ := sealer.Seal("123456:TEST_PARITY_TOKEN")
	sealedPass, _ := sealer.Seal("super-secret-backup-pass")
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: tgbot.SettingEnabled, Value: "true"})
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: tgbot.SettingToken, Value: sealedTok, Encrypted: true})
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: tgbot.SettingAdminIDs, Value: "7001"})
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: tgbot.SettingBackupSchedule, Value: "daily"})
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: tgbot.SettingBackupPassphrase, Value: sealedPass, Encrypted: true})

	node := &domain.Node{
		Name:           "eu-core",
		Role:           domain.NodeRoleStandalone,
		Status:         domain.NodeStatusActive,
		Engine:         domain.EngineKernel,
		Endpoint:       "198.51.100.77:44820",
		AgentVersion:   "v1.4.1",
		AgentTokenHash: auth.HashToken("tok-eu-core"),
		LastAudit:      json.RawMessage(`{"score":"optimal","system":{"ram_used_mb":256,"ram_total_mb":1024,"disk_free_gb":12.5,"disk_total_gb":20,"uptime_sec":7200}}`),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	adminTG := int64(7001)
	adminUser := &domain.User{TelegramID: &adminTG, Username: "boss", Language: "en", IsAdmin: true}
	_ = db.CreateUser(ctx, adminUser)

	peer := &domain.Peer{
		UserID:        adminUser.ID,
		NodeID:        node.ID,
		InterfaceName: "awg0",
		Protocol:      domain.ProtocolAWG,
		ClientID:      "PubKeyRouterTest111111111111111111111111111=",
		Name:          "Home Amnis",
		Status:        domain.PeerStatusActive,
		DeviceType:    domain.DeviceRouter,
		PublicKey:     "PubKeyRouterTest111111111111111111111111111=",
		AllowedIPs:    "10.8.1.2/32",
		RoutedCIDRs:   "192.168.1.0/24",
		RawConf:       "[Interface]\nPrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nAddress = 10.8.1.2/32\n",
		VPNURI:        "vpn://test-router-uri",
	}
	if err = db.CreatePeer(ctx, peer); err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}

	bus := plugins.NewBus()
	mgr := tgbot.NewManager(db, sealer, nil, nil, bus, nil,
		tgbot.WithServerURL(fake.srv.URL),
		tgbot.WithHTTPClient(fake.srv.Client()),
		tgbot.WithPollTimeout(2*time.Second),
		tgbot.WithBackupDirs(dataDir, backupDir),
	)
	mgr.Start(ctx)
	t.Cleanup(mgr.Stop)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !mgr.Status().Running {
		time.Sleep(15 * time.Millisecond)
	}
	if !mgr.Status().Running {
		t.Fatalf("bot failed to start: %+v", mgr.Status())
	}

	waitSubstr := func(method, substr string) {
		t.Helper()
		fake.waitCall(t, func(c recordedCall) bool {
			return c.Method == method && (strings.Contains(c.Text, substr) || strings.Contains(c.Body, substr))
		})
	}

	// 1. Admin clicks node detail -> sees telemetry; clicks harden -> bumps generation & sets enforce-d47
	fake.pushUpdate(&models.Update{
		ID: 1,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-1",
			From: models.User{ID: 7001, Username: "boss"},
			Data: "adm:node:view:" + node.ID,
		},
	})
	waitSubstr("sendMessage", "256/1024 MB")

	fake.pushUpdate(&models.Update{
		ID: 2,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-2",
			From: models.User{ID: 7001, Username: "boss"},
			Data: "adm:node:harden:" + node.ID,
		},
	})
	waitSubstr("sendMessage", "enforce-d47")
	refreshedNode, _ := db.GetNodeByID(ctx, node.ID)
	if refreshedNode.HardeningProfile != "enforce-d47" {
		t.Fatalf("HardeningProfile = %q, want enforce-d47", refreshedNode.HardeningProfile)
	}

	// 2. Admin toggles peer to disabled, and user requests router config + QR photo
	fake.pushUpdate(&models.Update{
		ID: 3,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-3",
			From: models.User{ID: 7001, Username: "boss"},
			Data: "adm:peer:toggle:" + peer.ID,
		},
	})
	waitSubstr("sendMessage", "disabled")

	fake.pushUpdate(&models.Update{
		ID: 4,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-4",
			From: models.User{ID: 7001, Username: "boss"},
			Data: "cfg:show:" + peer.ID,
		},
	})
	waitSubstr("sendMessage", "amnis route add 192.168.1.0/24")

	fake.pushUpdate(&models.Update{
		ID: 5,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-5",
			From: models.User{ID: 7001, Username: "boss"},
			Data: "cfg:qr:" + peer.ID,
		},
	})
	waitSubstr("sendPhoto", "nezia-qr.png")

	// 3. Scheduled encrypted backup delivers .nezia-backup.enc once and skips immediate re-run
	now := time.Now().UTC()
	if !mgr.CheckScheduledBackup(ctx, now) {
		t.Fatal("expected CheckScheduledBackup to deliver initial scheduled backup")
	}
	waitSubstr("sendDocument", ".nezia-backup.enc")
	if mgr.CheckScheduledBackup(ctx, now.Add(time.Hour)) {
		t.Fatal("expected CheckScheduledBackup to skip before 24h interval elapsed")
	}
}
