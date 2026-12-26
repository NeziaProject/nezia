// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/tgbot"
)

// TestBotIdentityContract enforces bot-identity § 3–5.5 invariants on ReplyKeyboard,
// slash command menu, and i18n emoji dictionary.
func TestBotIdentityContract(t *testing.T) {
	t.Parallel()

	// 1. ReplyKeyboard contract for both roles, modes, and locales.
	for _, lang := range []string{"ru", "en"} {
		for _, isAdmin := range []bool{false, true} {
			for _, clientMode := range []bool{false, true} {
				assertReplyKeyboardContract(t, lang, isAdmin, clientMode)
			}
		}
	}

	// 1b. Client Apps catalog MUST NOT contain any github.com download links.
	for _, app := range vpn.RecommendedClientApps() {
		for _, l := range app.Links {
			if strings.Contains(strings.ToLower(l.URL), "github.com") || strings.Contains(strings.ToLower(l.URLRU), "github.com") {
				t.Fatalf("client app %q link %q must not point to github.com", app.Name, l.Platform)
			}
		}
	}

	// 2. Minimal setMyCommands contract (only /start and /lang).
	for _, lang := range []string{"ru", "en"} {
		cmds := tgbot.DefaultBotCommands(lang)
		if len(cmds) != 2 || cmds[0].Command != "start" || cmds[1].Command != "lang" {
			t.Fatalf("lang=%s: unexpected slash menu commands: %+v", lang, cmds)
		}
	}

	// 3. Canonical emoji dictionary § 3 & RU/EN key parity.
	assertMessageMapsContract(t)
}

func assertReplyKeyboardContract(t *testing.T, lang string, isAdmin, clientMode bool) {
	t.Helper()
	kb := tgbot.ReplyMenuMarkupForMode(lang, isAdmin, clientMode)
	if kb == nil || !kb.ResizeKeyboard || !kb.IsPersistent {
		t.Fatalf("lang=%s admin=%v clientMode=%v: ResizeKeyboard and IsPersistent must be true", lang, isAdmin, clientMode)
	}
	if strings.TrimSpace(kb.InputFieldPlaceholder) == "" {
		t.Fatalf("lang=%s admin=%v clientMode=%v: InputFieldPlaceholder must be set", lang, isAdmin, clientMode)
	}
	primaryCount := 0
	for rIdx, row := range kb.Keyboard {
		if len(row) == 0 || len(row) > 2 {
			t.Fatalf("lang=%s admin=%v clientMode=%v row=%d: expected 1..2 buttons, got %d", lang, isAdmin, clientMode, rIdx, len(row))
		}
		for _, btn := range row {
			if btn.Style == "danger" {
				t.Fatalf("lang=%s admin=%v btn=%q: danger style forbidden on ReplyKeyboard", lang, isAdmin, btn.Text)
			}
			if btn.Style == "primary" {
				primaryCount++
			}
			if strings.ContainsAny(btn.Text, "0123456789()") {
				t.Fatalf("lang=%s admin=%v btn=%q: dynamic counters forbidden on ReplyKeyboard", lang, isAdmin, btn.Text)
			}
			if n := utf8.RuneCountInString(btn.Text); n > 18 {
				t.Fatalf("lang=%s admin=%v btn=%q: label exceeds 18 runes (%d)", lang, isAdmin, btn.Text, n)
			}
		}
	}
	if primaryCount != 1 {
		t.Fatalf("lang=%s admin=%v clientMode=%v: expected exactly 1 primary button on ReplyKeyboard, got %d", lang, isAdmin, clientMode, primaryCount)
	}
}

func assertMessageMapsContract(t *testing.T) {
	t.Helper()
	allMsgs := tgbot.AllMessageMaps()
	enMap, ruMap := allMsgs["en"], allMsgs["ru"]
	for k := range enMap {
		if _, ok := ruMap[k]; !ok {
			t.Errorf("missing RU translation for key %q", k)
		}
	}
	for k := range ruMap {
		if _, ok := enMap[k]; !ok {
			t.Errorf("missing EN translation for key %q", k)
		}
	}
	forbidden := []string{"🔍", "⬅️", "➡️", "✖️", "📷"}
	for lang, m := range allMsgs {
		for k, v := range m {
			for _, bad := range forbidden {
				if strings.Contains(v, bad) {
					t.Errorf("lang=%s key=%q contains forbidden emoji %q (bot-identity § 3)", lang, k, bad)
				}
			}
		}
	}
}

func TestBot20UXSubNonRotationEmergencyExitAndAdminParity(t *testing.T) {
	t.Parallel()
	db, sealer, bus, tg, _ := newTestEnv(t)
	ctx := t.Context()

	node := &domain.Node{
		Name:           "nl-main",
		Role:           domain.NodeRoleStandalone,
		Status:         domain.NodeStatusActive,
		Engine:         domain.EngineKernel,
		Endpoint:       "198.51.100.50:44820",
		AgentVersion:   "v1.6.2",
		AgentTokenHash: auth.HashToken("tok-main"),
	}
	if err := db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	adminTG := int64(1001)
	admin := &domain.User{TelegramID: &adminTG, Username: "boss", FirstName: "Boss", Language: "en", IsAdmin: true}
	_ = db.CreateUser(ctx, admin)

	aliceTG := int64(3003)
	alice := &domain.User{TelegramID: &aliceTG, Username: "alice", FirstName: "Alice", Language: "en"}
	_ = db.CreateUser(ctx, alice)

	peer := &domain.Peer{
		UserID:        alice.ID,
		NodeID:        node.ID,
		InterfaceName: "awg0",
		Protocol:      domain.ProtocolAWG,
		ClientID:      "PubKeySubCheck11111111111111111111111111111=",
		Name:          "Alice iPhone",
		Status:        domain.PeerStatusActive,
		DeviceType:    domain.DeviceStandard,
		PublicKey:     "PubKeySubCheck11111111111111111111111111111=",
		AllowedIPs:    "10.8.1.5/32",
		RawConf:       "[Interface]\nPrivateKey = AAAA\n",
		VPNURI:        "vpn://short-test-uri",
	}
	if err := db.CreatePeer(ctx, peer); err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}

	// Pre-issue a delivery token and verify viewing config detail NEVER rotates it.
	tokBefore := &domain.DeliveryToken{
		PeerID:    peer.ID,
		TokenHash: auth.HashToken("stable-token-must-not-rotate"),
		CreatedBy: alice.ID,
		CreatedAt: time.Now().UTC(),
	}
	if err := db.CreateDeliveryToken(ctx, tokBefore); err != nil {
		t.Fatalf("CreateDeliveryToken: %v", err)
	}

	s3Called := false
	cpOTACalled := false
	configureBot(t, db, sealer, true, "555666:TEST_BOT20_TOKEN_123456", "https://vpn.example.test")
	mgr := tgbot.NewManager(db, sealer, nil, nil, bus, nil,
		tgbot.WithServerURL(tg.srv.URL),
		tgbot.WithHTTPClient(tg.srv.Client()),
		tgbot.WithPollTimeout(50*time.Millisecond),
		tgbot.WithS3UploadHook(func(context.Context) (*tgbot.S3UploadSummary, error) {
			s3Called = true
			return &tgbot.S3UploadSummary{Key: "nezia/2026.tar.gz", Filename: "2026.tar.gz", SizeBytes: 2048, Pruned: 1}, nil
		}),
		tgbot.WithUpdatesProvider(func(context.Context, bool) (*tgbot.UpdatesSummary, error) {
			return &tgbot.UpdatesSummary{
				CurrentVersion: "v1.6.2", LatestVersion: "v1.7.0",
				UpdateAvailable: true, CanOTA: true, OTANodeName: "nl-main", Status: "ok",
			}, nil
		}),
		tgbot.WithCPUpgradeHook(func(context.Context, string, string) (*tgbot.CPUpgradeResult, error) {
			cpOTACalled = true
			return &tgbot.CPUpgradeResult{NodeID: node.ID, NodeName: "nl-main", TargetVersion: "v1.7.0", Generation: 4}, nil
		}),
	)
	mgr.Start(ctx)
	t.Cleanup(mgr.Stop)

	// 1. Viewing config detail must NOT revoke/rotate existing /sub token.
	tg.pushUpdate(&models.Update{
		ID: 1,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-show",
			From: models.User{ID: aliceTG, Username: "alice"},
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{ID: 77, Date: 1700000000, Chat: models.Chat{ID: aliceTG}},
			},
			Data: "cfg:show:" + peer.ID,
		},
	})
	editCall := tg.waitCall(t, func(c recordedCall) bool {
		return c.Method == "editMessageText" && c.ChatID == "3003" && strings.Contains(c.Text, "Alice iPhone")
	})
	if !strings.Contains(editCall.ReplyMarkup, "cfg:subwarn:"+peer.ID) {
		t.Fatalf("expected rotate confirmation button on active /sub, got %s", editCall.ReplyMarkup)
	}
	activeAfter, err := db.GetActiveDeliveryTokenByPeer(ctx, peer.ID)
	if err != nil || activeAfter.TokenHash != tokBefore.TokenHash {
		t.Fatalf("viewing config detail rotated existing /sub token! before=%s after=%+v err=%v", tokBefore.TokenHash, activeAfter, err)
	}

	// 2. Emergency exit: user starts FSM (request label) then taps ReplyKeyboard "📱 VPN Apps" -> cancels FSM.
	tg.pushUpdate(&models.Update{
		ID: 2,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-req",
			From: models.User{ID: aliceTG, Username: "alice"},
			Data: "req:dev:standard",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "3003" && strings.Contains(c.Text, "device name") })

	tg.pushUpdate(&models.Update{
		ID: 3,
		Message: &models.Message{
			Chat: models.Chat{ID: aliceTG},
			From: &models.User{ID: aliceTG, Username: "alice"},
			Text: "📱 VPN Apps",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "3003" && strings.Contains(c.Text, "DefaultVPN") })
	if reqs, _ := db.ListRequests(ctx, domain.RequestPending, 10, 0); len(reqs) != 0 {
		t.Fatalf("expected ReplyKeyboard emergency exit to abort FSM without creating request, got %d requests", len(reqs))
	}

	// 3. Admin triggers S3 upload & 1-Click CP OTA + receives backup.s3_failed alert.
	tg.pushUpdate(&models.Update{
		ID: 4,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-s3",
			From: models.User{ID: adminTG, Username: "boss"},
			Data: "adm:backup:s3",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "1001" && strings.Contains(c.Text, "nezia/2026.tar.gz") })
	if !s3Called {
		t.Fatal("expected S3 upload hook to be invoked")
	}

	tg.pushUpdate(&models.Update{
		ID: 5,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-ota",
			From: models.User{ID: adminTG, Username: "boss"},
			Data: "adm:cpota",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "1001" && strings.Contains(c.Text, "v1.7.0") })
	if !cpOTACalled {
		t.Fatal("expected CP OTA hook to be invoked")
	}

	bus.Publish(&plugins.Event{Type: "backup.s3_failed", Severity: "warn", Message: "bucket 403 forbidden"})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "bucket 403 forbidden") && strings.Contains(c.ReplyMarkup, "adm:backup:s3")
	})

	assertOTAAlertsDelivered(t, bus, tg, node.ID)

	// 4. Admin opens Users list via ReplyKeyboard "👥 Users".
	tg.pushUpdate(&models.Update{
		ID: 6,
		Message: &models.Message{
			Chat: models.Chat{ID: adminTG},
			From: &models.User{ID: adminTG, Username: "boss"},
			Text: "👥 Users",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Users") && strings.Contains(c.ReplyMarkup, "@alice")
	})

	// 5. Admin toggles Client Mode <-> Admin Mode cleanly.
	tg.pushUpdate(&models.Update{
		ID: 7,
		Message: &models.Message{
			Chat: models.Chat{ID: adminTG},
			From: &models.User{ID: adminTG, Username: "boss"},
			Text: "👤 Client Mode",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Client Mode") && strings.Contains(c.ReplyMarkup, "Admin Mode")
	})

	tg.pushUpdate(&models.Update{
		ID: 8,
		Message: &models.Message{
			Chat: models.Chat{ID: adminTG},
			From: &models.User{ID: adminTG, Username: "boss"},
			Text: "🛡 Admin Mode",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Admin Mode") && strings.Contains(c.ReplyMarkup, "Client Mode")
	})

	// 6. Invite 1-click redemption via /start inv_<code> provisions peer and notifies admin.
	fl := &fleet.Service{Store: db, Bus: bus}
	inv, err := fl.CreateInvite(ctx, &fleet.CreateInviteInput{
		Label:   "VIP",
		NodeID:  node.ID,
		MaxUses: 2,
		ActorID: admin.ID,
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	bobTG := int64(4004)
	tg.pushUpdate(&models.Update{
		ID: 9,
		Message: &models.Message{
			Chat: models.Chat{ID: bobTG},
			From: &models.User{ID: bobTG, Username: "bob", FirstName: "Bob", LanguageCode: "en"},
			Text: "/start inv_" + inv.Code,
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "4004" && strings.Contains(c.Text, "Invite redeemed")
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Invite Redeemed") && strings.Contains(c.Text, "@bob")
	})
}

func assertOTAAlertsDelivered(t *testing.T, bus *plugins.Bus, tg *fakeTGAPI, nodeID string) {
	t.Helper()
	bus.Publish(&plugins.Event{Type: "cp.upgraded", Severity: "info", Message: "Control Plane upgraded to v1.7.1"})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Control Plane upgraded to v1.7.1")
	})

	bus.Publish(&plugins.Event{Type: "agent.upgraded", NodeID: nodeID, Severity: "info", Message: "Node nl-main agent upgraded to v1.9.0"})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" &&
			strings.Contains(c.Text, "Node nl-main agent upgraded to v1.9.0") &&
			strings.Contains(c.ReplyMarkup, "adm:node:view:"+nodeID) &&
			strings.Contains(c.ReplyMarkup, "adm:updates")
	})

	bus.Publish(&plugins.Event{Type: "agent.upgrade_failed", NodeID: nodeID, Severity: "crit", Message: "Node nl-main agent upgrade failed: checksum mismatch"})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" &&
			strings.Contains(c.Text, "checksum mismatch") &&
			strings.Contains(c.ReplyMarkup, "adm:updates")
	})
}
