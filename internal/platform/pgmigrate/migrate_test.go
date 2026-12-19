// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/delivery"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
	"github.com/NeziaProject/nezia/internal/platform/tgbot"
)

func strPtr(s string) *string { return &s }
func i64Ptr(v int64) *int64   { return &v }

func buildSampleV1Snapshot(t *testing.T) (snap *V1Snapshot, adminPass, totpSecret, agentTok, deliveryTok string) {
	t.Helper()
	adminPass = "StrongV1AdminPassword!"
	pwHash, err := auth.HashPassword(adminPass)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	totpSecret = "JBSWY3DPEHPK3PXP"
	agentTok = "v1-node-secret-enrolment-token-32b"
	deliveryTok = "v1-delivery-link-secret-token-32b"

	kp, _ := vpn.GenerateKeyPair()
	srvKP, _ := vpn.GenerateKeyPair()
	psk, _ := vpn.GenerateSymmetricKey()
	hpk, _ := vpn.GenerateSymmetricKey()
	awgParams := &vpn.AWGParams{
		EndpointHost:        "198.51.100.10",
		ListenPort:          5559,
		ServerPublicKey:     srvKP.PublicKey,
		SubnetPrefix:        "10.8.1",
		HeaderProtectionKey: hpk,
		S1:                  "41", S2: "41", S3: "41", S4: "41",
	}
	conf, err := vpn.RenderClientConf(awgParams, kp.PrivateKey, psk, "10.8.1.2/32", false)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	vpnURI, err := vpn.BuildAmneziaVPNURI(awgParams, conf, kp.PrivateKey, psk, "10.8.1.2/32", "Alice Phone")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI: %v", err)
	}

	ts1 := "2026-11-01T10:15:00Z"
	ts2 := "2026-11-01T10:45:00Z"
	ts3 := "2026-11-02T12:00:00+00:00"

	snap = &V1Snapshot{
		Users: []V1User{
			{
				InstallationUUID: "11111111-1111-4111-8111-111111111111",
				APIKeyHash:       strPtr(auth.HashToken("user-api-key")),
				TelegramID:       10001,
				Username:         strPtr("alice"),
				FirstName:        strPtr("Alice"),
				LastName:         strPtr("Example"),
				RegisteredAt:     &ts1,
				IsAdmin:          true,
			},
			{
				InstallationUUID: "", // triggers deterministic UUID fallback
				TelegramID:       10002,
				Username:         strPtr("bob"),
				FirstName:        strPtr("Bob"),
				RegisteredAt:     &ts2,
			},
		},
		AdminAccounts: []V1AdminAccount{
			{
				ID:           1,
				Username:     "admin",
				PasswordHash: pwHash,
				TelegramID:   i64Ptr(10001),
				TOTPSecret:   strPtr(totpSecret),
				IsActive:     true,
				CreatedAt:    &ts1,
				LastLoginAt:  &ts3,
			},
			{
				ID:           2,
				Username:     "disabled_admin",
				PasswordHash: pwHash,
				IsActive:     false,
				CreatedAt:    &ts1,
			},
		},
		Nodes: []V1Node{
			{
				ID:                 1,
				Name:               "entry-1",
				Role:               "entry",
				Endpoint:           strPtr("198.51.100.10:5559"),
				Status:             "active",
				Health:             strPtr("healthy"),
				CreatedAt:          &ts1,
				DesiredGeneration:  14,
				ReportedGeneration: 14,
				AgentVersion:       strPtr("0.10.0"),
				PollInterval:       30,
				AgentTokenHash:     strPtr(auth.HashToken(agentTok)),
				AWGServerConfig:    json.RawMessage(`{"container":"host","tool":"awg","config_path":"/etc/amnezia/amneziawg/awg-clients.conf","listen_port":5559}`),
				AWGClientParams:    json.RawMessage(`{"host":"198.51.100.10","port":"5559","public_key":"` + srvKP.PublicKey + `","subnet_prefix":"10.8.1","s1":41}`),
				LastAudit:          json.RawMessage(`{"score":"optimal","instances":[{"name":"awg-clients","runtime":"host-kernel","protocol":"3.1-mode-a","listen_port":5559,"peers_count":1,"rx_bytes":100,"tx_bytes":200}]}`),
				LastSeenAt:         &ts3,
			},
			{
				ID:             2,
				Name:           "ru-relay-1",
				Role:           "relay",
				Endpoint:       strPtr("203.0.113.20"),
				Status:         "active",
				AgentTokenHash: strPtr(auth.HashToken("relay-token")),
				CreatedAt:      &ts1,
			},
		},
		VPNConfigs: []V1VPNConfig{
			{
				ID:                10,
				UserID:            10001,
				UserUUID:          strPtr("11111111-1111-4111-8111-111111111111"),
				NodeID:            i64Ptr(1),
				ClientID:          kp.PublicKey,
				ProfileName:       "alice-default",
				CustomName:        strPtr("Alice Phone"),
				VPNURI:            strPtr(vpnURI),
				Status:            "active",
				PublicKey:         strPtr(kp.PublicKey),
				PresharedKey:      strPtr(psk),
				AllowedIPs:        strPtr("10.8.1.2/32"),
				PendingGeneration: i64Ptr(14),
				TrafficRx:         987654321,
				TrafficTx:         123456789,
				LastRxCount:       5000,
				LastTxCount:       6000,
				LastHandshake:     &ts3,
				AWGCreatedAt:      &ts1,
			},
		},
		DeliveryTokens: []V1DeliveryToken{
			{
				ID:               "22222222-2222-4222-8222-222222222222",
				ConfigID:         10,
				TokenHash:        auth.HashToken(deliveryTok),
				CreatedByAdminID: 10001,
				CreatedAt:        &ts1,
				AccessCount:      3,
			},
		},
		RelayForwards: []V1RelayForward{
			{
				ID:           5,
				RelayNodeID:  i64Ptr(2),
				TargetNodeID: 1,
				Protocol:     "udp",
				ListenHost:   "203.0.113.20",
				ListenPort:   44321,
				TargetPort:   5559,
				Region:       "ru",
				Label:        "Moscow L4",
				IsDefault:    true,
				Enabled:      true,
				BytesIn:      10000,
				BytesOut:     20000,
				LastBytesIn:  4000,
				LastBytesOut: 8000,
				PacketsIn:    15,
				PacketsOut:   25,
				CreatedAt:    &ts1,
			},
		},
		VPNRequests: []V1VPNRequest{
			{ID: 7, UserID: 10002, Protocol: "amnezia-awg", RequestedName: strPtr("Bob Laptop"), Status: "completed", RequestedAt: &ts2},
		},
		Tickets: []V1Ticket{
			{ID: 8, UserID: 10002, Topic: "Need help", Category: strPtr("connection"), Status: "pending", CreatedAt: &ts2},
		},
		TicketMessages: []V1TicketMessage{
			{ID: 81, TicketID: 8, SenderID: 10002, Text: "Cannot connect", CreatedAt: &ts2},
			{ID: 82, TicketID: 8, SenderID: 10001, Text: "Fixed route", CreatedAt: &ts3},
		},
		TrafficSnapshots: []V1TrafficSnapshot{
			{ID: 1, ConfigID: 10, UserID: 10001, RxBytes: 100, TxBytes: 200, CapturedAt: &ts1},
			{ID: 2, ConfigID: 10, UserID: 10001, RxBytes: 300, TxBytes: 400, CapturedAt: &ts2}, // same hour bucket -> aggregated
			{ID: 3, ConfigID: 10, UserID: 10001, RxBytes: 500, TxBytes: 600, CapturedAt: &ts3},
		},
		AuditLogs: []V1AuditLog{
			{ID: 1, AdminID: 10001, Action: "create_config", TargetID: strPtr("10"), Details: json.RawMessage(`{"via":"bot"}`), CreatedAt: &ts1},
		},
		SystemSettings: []V1SystemSetting{
			{Key: "autopilot_enabled", Value: "true"},
		},
	}
	return snap, adminPass, totpSecret, agentTok, deliveryTok
}

func TestEndToEndMigratePGVerifyAndRuntimeCompatibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dataDir := t.TempDir()
	snap, adminPass, totpSecret, agentTok, deliveryTok := buildSampleV1Snapshot(t)

	snapPath := filepath.Join(t.TempDir(), "v1.json")
	rawSnap, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if writeErr := os.WriteFile(snapPath, rawSnap, 0o600); writeErr != nil {
		t.Fatalf("write snapshot: %v", writeErr)
	}
	loaded, err := LoadSnapshot(ctx, &SourceOptions{FromJSON: snapPath})
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	sealer, err := LoadOrCreateSealer(dataDir, true)
	if err != nil {
		t.Fatalf("LoadOrCreateSealer: %v", err)
	}
	plan, err := Transform(loaded, sealer, TransformOptions{
		BotToken:    "123456:TEST-BOT-TOKEN-XYZ",
		BotAdminIDs: "10001",
	})
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}

	assertDryRunAndApply(t, ctx, dataDir, plan, sealer)
	assertMigratedRuntime(t, ctx, dataDir, sealer, adminPass, totpSecret, agentTok, deliveryTok)
}

func assertDryRunAndApply(t *testing.T, ctx context.Context, dataDir string, plan *V2Plan, sealer *auth.Sealer) {
	t.Helper()
	dryRep, err := Apply(ctx, plan, sealer, ApplyOptions{DataDir: dataDir, DryRun: true})
	if err != nil {
		t.Fatalf("Apply dry-run: %v", err)
	}
	if !dryRep.DryRun || dryRep.Counts.Users != 2 || dryRep.Counts.Admins != 1 || dryRep.Counts.TrafficSnapshots != 2 {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "nezia.db")); !os.IsNotExist(statErr) {
		t.Fatal("dry-run must not write nezia.db")
	}

	rep, err := Apply(ctx, plan, sealer, ApplyOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !rep.Verified || rep.TotalPeerRx != 987654321 || rep.TotalRelayTx != 20000 {
		t.Fatalf("unexpected apply report: %+v", rep)
	}

	if _, overwriteErr := Apply(ctx, plan, sealer, ApplyOptions{DataDir: dataDir}); overwriteErr == nil {
		t.Fatal("expected error overwriting existing nezia.db without --force")
	}
	rep2, err := Apply(ctx, plan, sealer, ApplyOptions{DataDir: dataDir, Force: true})
	if err != nil || rep2.BackupPath == "" {
		t.Fatalf("Apply --force failed: err=%v backup=%q", err, rep2.BackupPath)
	}
}

func assertMigratedRuntime(t *testing.T, ctx context.Context, dataDir string, sealer *auth.Sealer, adminPass, totpSecret, agentTok, deliveryTok string) {
	t.Helper()
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatalf("sqlite.Open migrated db: %v", err)
	}
	defer func() { _ = db.Close() }()

	assertMigratedAdminAndBot(t, ctx, db, sealer, adminPass, totpSecret)
	node := assertMigratedNodeAndPeers(t, ctx, db, agentTok, deliveryTok)
	assertMigratedSupportAndHistory(t, ctx, db, node.ID)
}

func assertMigratedAdminAndBot(t *testing.T, ctx context.Context, db *sqlite.DB, sealer *auth.Sealer, adminPass, totpSecret string) {
	t.Helper()
	adm, err := db.GetAdminByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("GetAdminByUsername: %v", err)
	}
	ok, err := auth.VerifyPassword(adminPass, adm.PasswordHash)
	if err != nil || !ok {
		t.Fatalf("migrated Argon2id hash failed verification: ok=%v err=%v", ok, err)
	}
	decTOTP, err := sealer.Open(adm.TOTPSecretEnc)
	if err != nil || decTOTP != totpSecret || !adm.TOTPEnabled {
		t.Fatalf("migrated TOTP failed: dec=%q enabled=%v err=%v", decTOTP, adm.TOTPEnabled, err)
	}
	botCfg, err := tgbot.LoadConfig(ctx, db, sealer)
	if err != nil || !botCfg.Enabled || botCfg.Token != "123456:TEST-BOT-TOKEN-XYZ" || !botCfg.AdminIDs[10001] {
		t.Fatalf("migrated tgbot config mismatch: %+v err=%v", botCfg, err)
	}
}

func assertMigratedNodeAndPeers(t *testing.T, ctx context.Context, db *sqlite.DB, agentTok, deliveryTok string) *domain.Node {
	t.Helper()
	node, err := db.GetNodeByTokenHash(ctx, auth.HashToken(agentTok))
	if err != nil {
		t.Fatalf("GetNodeByTokenHash: %v", err)
	}
	if node.DesiredGeneration != 14 || node.ReportedGeneration != 14 || node.Engine != domain.EngineKernel {
		t.Fatalf("migrated node mismatch: %+v", node)
	}
	var cp vpn.AWGParams
	if unmErr := json.Unmarshal(node.AWGClientParams, &cp); unmErr != nil || cp.EndpointHost != "198.51.100.10" || cp.ListenPort != 5559 || cp.S1 != "41" {
		t.Fatalf("normalized awg_client_params mismatch: %s (err=%v)", string(node.AWGClientParams), unmErr)
	}
	ifaces, err := db.ListNodeInterfaces(ctx, node.ID)
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "awg-clients" {
		t.Fatalf("migrated node_interfaces mismatch: %+v err=%v", ifaces, err)
	}
	peers, total, err := db.ListPeers(ctx, &store.PeerFilter{NodeID: node.ID})
	if err != nil || total != 1 || peers[0].UserID != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("migrated peers mismatch: total=%d peers=%+v err=%v", total, peers, err)
	}
	if !strings.Contains(peers[0].RawConf, "[Interface]") || peers[0].LastRxCount != 5000 {
		t.Fatalf("peer raw_conf or delta baseline missing: rawConfLen=%d lastRx=%d", len(peers[0].RawConf), peers[0].LastRxCount)
	}
	delSvc := &delivery.Service{Store: db}
	payload, err := delSvc.Resolve(ctx, deliveryTok, "", vpn.RelayModeUniversal)
	if err != nil || !payload.HasConf || payload.SelectedRouteLabel != "Moscow L4" {
		t.Fatalf("migrated /sub delivery token failed: payload=%+v err=%v", payload, err)
	}
	return node
}

func assertMigratedSupportAndHistory(t *testing.T, ctx context.Context, db *sqlite.DB, nodeID string) {
	t.Helper()
	tickets, err := db.ListTickets(ctx, "", "", 10, 0)
	if err != nil || len(tickets) != 1 || tickets[0].Status != domain.TicketOpen {
		t.Fatalf("migrated tickets mismatch: %+v err=%v", tickets, err)
	}
	fullTicket, err := db.GetTicketByID(ctx, tickets[0].ID)
	if err != nil || len(fullTicket.Messages) != 2 || fullTicket.Messages[0].Sender != "user" || fullTicket.Messages[1].Sender != "admin" {
		t.Fatalf("migrated ticket messages mismatch: %+v err=%v", fullTicket, err)
	}
	snaps, err := db.ListTrafficSnapshots(ctx, nodeID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(snaps) != 2 || snaps[0].TotalRx != 400 || snaps[1].TotalRx != 500 {
		t.Fatalf("migrated traffic snapshots mismatch: %+v err=%v", snaps, err)
	}
}

func TestSourceValidationAndExportSQL(t *testing.T) {
	t.Parallel()
	sqlText := ExportSQL()
	for _, tbl := range []string{"users", "admin_accounts", "nodes", "vpn_configs", "config_delivery_tokens", "relay_forwards"} {
		if !strings.Contains(sqlText, tbl) {
			t.Errorf("ExportSQL missing table %s", tbl)
		}
	}
	if _, err := LoadSnapshot(context.Background(), &SourceOptions{PGContainer: "--bad-flag"}); err == nil {
		t.Fatal("expected invalid container name error")
	}
	if _, err := LoadSnapshot(context.Background(), &SourceOptions{}); err == nil {
		t.Fatal("expected error when no source specified")
	}
}
