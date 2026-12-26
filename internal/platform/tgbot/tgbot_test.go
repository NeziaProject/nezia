// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/httpapi"
	"github.com/NeziaProject/nezia/internal/platform/logger"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
	"github.com/NeziaProject/nezia/internal/platform/tgbot"
)

type recordedCall struct {
	Method      string
	ChatID      string
	Text        string
	ReplyMarkup string
	Body        string
}

type fakeTGAPI struct {
	srv       *httptest.Server
	updates   chan models.Update
	mu        sync.Mutex
	failGetMe bool
	calls     []recordedCall
	notify    chan struct{}
}

func newFakeTGAPI(t *testing.T) *fakeTGAPI {
	t.Helper()
	f := &fakeTGAPI{
		updates: make(chan models.Update, 32),
		notify:  make(chan struct{}, 64),
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTGAPI) setFailGetMe(v bool) {
	f.mu.Lock()
	f.failGetMe = v
	f.mu.Unlock()
}

func (f *fakeTGAPI) pushUpdate(u *models.Update) {
	f.updates <- *u
}

func (f *fakeTGAPI) serveHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	method := parts[len(parts)-1]
	w.Header().Set("Content-Type", "application/json")

	switch method {
	case "getMe":
		f.mu.Lock()
		fail := f.failGetMe
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":999,"is_bot":true,"first_name":"Nezia","username":"nezia_test_bot"}}`))
	case "getUpdates":
		select {
		case u := <-f.updates:
			resp := map[string]any{"ok": true, "result": []models.Update{u}}
			_ = json.NewEncoder(w).Encode(resp)
		case <-r.Context().Done():
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		case <-time.After(15 * time.Millisecond):
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
		}
	case "answerCallbackQuery":
		f.record(&recordedCall{Method: method})
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	default:
		call := recordedCall{Method: method}
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			if err := r.ParseMultipartForm(4 << 20); err == nil {
				call.ChatID = r.FormValue("chat_id")
				call.Text = r.FormValue("text")
				call.ReplyMarkup = r.FormValue("reply_markup")
				if call.Text == "" {
					call.Text = r.FormValue("caption")
				}
				for _, field := range []string{"document", "photo"} {
					if r.MultipartForm != nil && len(r.MultipartForm.File[field]) > 0 {
						fh := r.MultipartForm.File[field][0]
						if file, err := fh.Open(); err == nil {
							b, _ := io.ReadAll(file)
							_ = file.Close()
							call.Body = fh.Filename + ":" + string(b)
						}
					}
				}
			}
		} else {
			b, _ := io.ReadAll(r.Body)
			call.Body = string(b)
		}
		f.record(&call)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}
}

func (f *fakeTGAPI) record(c *recordedCall) {
	f.mu.Lock()
	f.calls = append(f.calls, *c)
	f.mu.Unlock()
	select {
	case f.notify <- struct{}{}:
	default:
	}
}

func (f *fakeTGAPI) waitCall(t *testing.T, pred func(recordedCall) bool) recordedCall {
	t.Helper()
	deadline := time.After(4 * time.Second)
	for {
		f.mu.Lock()
		for _, c := range f.calls {
			if pred(c) {
				f.mu.Unlock()
				return c
			}
		}
		f.mu.Unlock()
		select {
		case <-f.notify:
		case <-deadline:
			f.mu.Lock()
			snapshot := append([]recordedCall(nil), f.calls...)
			f.mu.Unlock()
			t.Fatalf("timed out waiting for Telegram API call; recorded=%+v", snapshot)
		}
	}
}

func newTestEnv(t *testing.T) (*sqlite.DB, *auth.Sealer, *plugins.Bus, *fakeTGAPI, *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "nezia.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, err := auth.GenerateMasterKey()
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	sealer, err := auth.NewSealer(key)
	if err != nil {
		t.Fatalf("sealer: %v", err)
	}
	return db, sealer, plugins.NewBus(), newFakeTGAPI(t), &bytes.Buffer{}
}

func configureBot(t *testing.T, db *sqlite.DB, sealer *auth.Sealer, enabled bool, token, publicURL string) {
	t.Helper()
	ctx := context.Background()
	enVal := "false"
	if enabled {
		enVal = "true"
	}
	sealedTok, err := sealer.Seal(token)
	if err != nil {
		t.Fatalf("seal token: %v", err)
	}
	settings := []domain.SystemSetting{
		{Key: tgbot.SettingEnabled, Value: enVal},
		{Key: tgbot.SettingToken, Value: sealedTok, Encrypted: true},
		{Key: tgbot.SettingAdminIDs, Value: "1001"},
		{Key: tgbot.SettingPublicBaseURL, Value: publicURL},
	}
	for i := range settings {
		if err := db.UpsertSetting(ctx, &settings[i]); err != nil {
			t.Fatalf("upsert setting %s: %v", settings[i].Key, err)
		}
	}
}

func TestManagerLiveReloadAndTokenRedaction(t *testing.T) {
	t.Parallel()
	db, sealer, bus, tg, logBuf := newTestEnv(t)
	log := logger.New(logBuf, "debug", "tgbot-test")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr := tgbot.NewManager(db, sealer, nil, nil, bus, log,
		tgbot.WithServerURL(tg.srv.URL),
		tgbot.WithHTTPClient(tg.srv.Client()),
		tgbot.WithPollTimeout(50*time.Millisecond),
	)
	mgr.Start(ctx)
	defer mgr.Stop()

	if st := mgr.Status(); st.Running {
		t.Fatalf("expected bot stopped initially, got %+v", st)
	}

	const secretTok = "123456789:TEST_SECRET_TOKEN_DO_NOT_LEAK_999"
	tg.setFailGetMe(true)
	configureBot(t, db, sealer, true, secretTok, "https://vpn.example.test")
	mgr.Reload(ctx)

	st := mgr.Status()
	if st.Running || st.LastError == "" {
		t.Fatalf("expected failed start with last_error, got %+v", st)
	}
	if strings.Contains(st.LastError, secretTok) || strings.Contains(logBuf.String(), secretTok) {
		t.Fatalf("raw bot token leaked into status or logs!")
	}
	if got := tgbot.RedactToken("Post https://api.telegram.org/bot"+secretTok+"/getMe: fail", secretTok); strings.Contains(got, secretTok) {
		t.Fatalf("RedactToken failed: %s", got)
	}

	// Recover and start live
	tg.setFailGetMe(false)
	mgr.Reload(ctx)
	st = mgr.Status()
	if !st.Running || st.BotUsername != "nezia_test_bot" || st.LastError != "" {
		t.Fatalf("expected running bot, got %+v", st)
	}
	firstStart := st.StartedAt

	// Idempotent reload with unchanged config must not restart instance
	mgr.Reload(ctx)
	if mgr.Status().StartedAt != firstStart {
		t.Fatalf("expected idempotent reload to keep running instance")
	}

	// Live disable via settings without process restart
	configureBot(t, db, sealer, false, secretTok, "https://vpn.example.test")
	mgr.Reload(ctx)
	if mgr.Status().Running {
		t.Fatalf("expected bot stopped after live disable")
	}
}

func TestUserRequestApproveProvisionConfigAndAlerts(t *testing.T) {
	t.Parallel()
	db, sealer, bus, tg, logBuf := newTestEnv(t)
	log := logger.New(logBuf, "info", "tgbot-test")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Seed active standalone AWG 3.1 node with RFC 5737 endpoint
	srvKP, err := vpn.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	paramsRaw, _ := json.Marshal(vpn.AWGParams{
		EndpointHost:    "198.51.100.10",
		ListenPort:      51820,
		ServerPublicKey: srvKP.PublicKey,
		SubnetPrefix:    "10.8.1",
		DNS1:            "1.1.1.1",
		Jc:              "4", Jmin: "40", Jmax: "70", S1: "15", S2: "20", S3: "10", S4: "12",
		H1: "100-200", H2: "300-400", H3: "500-600", H4: "700-800",
	})
	node := &domain.Node{
		Name: "nl-test-1", Role: domain.NodeRoleStandalone, Status: domain.NodeStatusActive,
		Endpoint: "198.51.100.10:51820", AgentTokenHash: auth.HashToken("tok"),
		AWGClientParams: paramsRaw,
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("create node: %v", err)
	}

	configureBot(t, db, sealer, true, "111222:TEST_BOT_TOKEN_FLOW_12345", "https://vpn.example.test")
	mgr := tgbot.NewManager(db, sealer, nil, nil, bus, log,
		tgbot.WithServerURL(tg.srv.URL),
		tgbot.WithHTTPClient(tg.srv.Client()),
		tgbot.WithPollTimeout(50*time.Millisecond),
	)
	mgr.Start(ctx)
	defer mgr.Stop()

	// 1. User /start & /lang toggle
	tg.pushUpdate(&models.Update{
		ID: 1,
		Message: &models.Message{
			Chat: models.Chat{ID: 2002},
			From: &models.User{ID: 2002, Username: "alice", FirstName: "Alice", LanguageCode: "en"},
			Text: "/start",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "2002" && strings.Contains(c.Text, "Nezia VPN") })

	// 2. User submits VPN request for Amnis Router
	tg.pushUpdate(&models.Update{
		ID: 2,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-1",
			From: models.User{ID: 2002, Username: "alice"},
			Data: "req:dev:router",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "2002" && strings.Contains(c.Text, "device name") })

	tg.pushUpdate(&models.Update{
		ID: 3,
		Message: &models.Message{
			Chat: models.Chat{ID: 2002},
			From: &models.User{ID: 2002, Username: "alice"},
			Text: "Amnis Keenetic",
		},
	})
	// Admin 1001 receives real-time request card via plugins.Bus
	adminCard := tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "Amnis Keenetic") && strings.Contains(c.ReplyMarkup, "req:approve:")
	})

	reqs, err := db.ListRequests(ctx, domain.RequestPending, 10, 0)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("expected 1 pending request, got %d (err=%v, card=%s)", len(reqs), err, adminCard.Text)
	}

	// 3. Admin approves -> provisions peer -> user gets initial /sub/ link + config card with vpn:// action
	tg.pushUpdate(&models.Update{
		ID: 4,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-2",
			From: models.User{ID: 1001, Username: "boss"},
			Data: "req:approve:" + reqs[0].ID,
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "2002" && strings.Contains(c.Text, "https://vpn.example.test/sub/") && strings.Contains(c.ReplyMarkup, "copy_text")
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "2002" && strings.Contains(c.Text, "Amnis Keenetic") && strings.Contains(c.ReplyMarkup, "cfg:uri:")
	})

	peers, total, err := db.ListPeers(ctx, nil)
	if err != nil || total != 1 || peers[0].DeviceType != domain.DeviceRouter {
		t.Fatalf("expected 1 router peer provisioned, got total=%d err=%v", total, err)
	}

	// 4. User downloads .conf document
	tg.pushUpdate(&models.Update{
		ID: 5,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-3",
			From: models.User{ID: 2002, Username: "alice"},
			Data: "cfg:conf:" + peers[0].ID,
		},
	})
	doc := tg.waitCall(t, func(c recordedCall) bool { return c.Method == "sendDocument" && c.ChatID == "2002" })
	if !strings.Contains(doc.Body, "[Interface]") || !strings.Contains(doc.Body, "MTU = 1340") {
		t.Fatalf("unexpected router .conf document: %s", doc.Body)
	}

	// 5. Ticket created by user + WebUI admin reply delivered via plugins.Bus
	tg.pushUpdate(&models.Update{
		ID: 6,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-4",
			From: models.User{ID: 2002, Username: "alice"},
			Data: "tk:cat:router",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "2002" && strings.Contains(c.Text, "Describe your issue")
	})

	tg.pushUpdate(&models.Update{
		ID: 7,
		Message: &models.Message{
			Chat: models.Chat{ID: 2002},
			From: &models.User{ID: 2002, Username: "alice"},
			Text: "MTU question",
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "1001" && strings.Contains(c.Text, "MTU question") })
	tks, _ := db.ListTickets(ctx, "", domain.TicketOpen, 10, 0)
	bus.Publish(&plugins.Event{Type: "ticket.replied", TargetID: tks[0].ID, Message: "Use MTU 1340"})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "2002" && strings.Contains(c.Text, "Use MTU 1340") })

	// 6. Real-time fleet alert via plugins.Bus
	bus.Publish(&plugins.Event{Type: "node.offline", NodeID: node.ID, Severity: "crit", Message: "nl-test-1 unreachable"})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.Text, "nl-test-1 unreachable")
	})
}

func TestWebOTPAntiCSRFAndEndToEndHTTPExchange(t *testing.T) {
	t.Parallel()
	db, sealer, bus, tg, logBuf := newTestEnv(t)
	log := logger.New(logBuf, "info", "tgbot-otp-test")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	configureBot(t, db, sealer, true, "333444:TEST_OTP_TOKEN_1234567890", "")
	mgr := tgbot.NewManager(db, sealer, nil, nil, bus, log,
		tgbot.WithServerURL(tg.srv.URL),
		tgbot.WithHTTPClient(tg.srv.Client()),
		tgbot.WithPollTimeout(50*time.Millisecond),
	)
	mgr.Start(ctx)
	defer mgr.Stop()

	srv := httpapi.New(&httpapi.Config{BackupDir: t.TempDir()}, db, sealer, bus, log)
	srv.SetBotReloadHook(mgr.Reload)
	srv.SetBotStatusProvider(func() httpapi.BotStatus {
		st := mgr.Status()
		return httpapi.BotStatus{Enabled: st.Enabled, Running: st.Running, BotUsername: st.BotUsername}
	})
	apiTS := httptest.NewServer(srv.Handler())
	defer apiTS.Close()

	// Seed admin linked to Telegram ID 1001
	pwHash, err := auth.HashPassword("StrongPass!2026")
	if err != nil {
		t.Fatalf("hash pw: %v", err)
	}
	adminTG := int64(1001)
	if err = db.CreateAdmin(ctx, &domain.AdminAccount{
		Username: "admin", PasswordHash: pwHash, TelegramID: &adminTG,
	}); err != nil {
		t.Fatalf("create admin: %v", err)
	}

	// 1. Start Bot OTP via HTTP API
	startResp := postJSON(t, apiTS.URL+"/api/v1/auth/bot-otp/start", map[string]string{"username": "admin"})
	if startResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on bot-otp/start, got %d", startResp.StatusCode)
	}
	var startOut struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
		BotUsername string `json:"bot_username"`
	}
	_ = json.NewDecoder(startResp.Body).Decode(&startOut)
	_ = startResp.Body.Close()
	if startOut.BotUsername != "nezia_test_bot" || len(startOut.Code) != 6 {
		t.Fatalf("unexpected bot-otp start payload: %+v", startOut)
	}

	// 2. Wrong Telegram user cannot confirm another admin's OTP
	tg.pushUpdate(&models.Update{
		ID: 10,
		Message: &models.Message{
			Chat: models.Chat{ID: 9999},
			From: &models.User{ID: 9999, Username: "intruder"},
			Text: "/start weblogin_" + startOut.Code,
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "9999" && strings.Contains(c.Text, "different administrator")
	})

	// 3. Linked admin opens deep-link: MUST show confirmation prompt (NOT auto-approve, anti-Login-CSRF!)
	tg.pushUpdate(&models.Update{
		ID: 11,
		Message: &models.Message{
			Chat: models.Chat{ID: 1001},
			From: &models.User{ID: 1001, Username: "boss"},
			Text: "/start weblogin_" + startOut.Code,
		},
	})
	tg.waitCall(t, func(c recordedCall) bool {
		return c.ChatID == "1001" && strings.Contains(c.ReplyMarkup, "otp:approve:"+startOut.ChallengeID)
	})

	// Exchange before clicking inline button MUST fail with 409 Conflict
	preEx := postJSON(t, apiTS.URL+"/api/v1/auth/bot-otp/exchange", map[string]string{
		"challenge_id": startOut.ChallengeID, "code": startOut.Code,
	})
	_ = preEx.Body.Close()
	if preEx.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 before explicit button confirmation (anti-CSRF), got %d", preEx.StatusCode)
	}

	// 4. Admin clicks explicit Confirm button
	tg.pushUpdate(&models.Update{
		ID: 12,
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb-otp-ok",
			From: models.User{ID: 1001, Username: "boss"},
			Data: "otp:approve:" + startOut.ChallengeID,
		},
	})
	tg.waitCall(t, func(c recordedCall) bool { return c.ChatID == "1001" && strings.Contains(c.Text, "login approved") })

	// 5. Exchange succeeds and issues HttpOnly session cookie
	exResp := postJSON(t, apiTS.URL+"/api/v1/auth/bot-otp/exchange", map[string]string{
		"challenge_id": startOut.ChallengeID, "code": startOut.Code,
	})
	_ = exResp.Body.Close()
	if exResp.StatusCode != http.StatusOK || len(exResp.Cookies()) == 0 {
		t.Fatalf("expected 200 + session cookie on exchange, got %d cookies=%d", exResp.StatusCode, len(exResp.Cookies()))
	}

	// 6. Replay exchange MUST fail with 401
	replay := postJSON(t, apiTS.URL+"/api/v1/auth/bot-otp/exchange", map[string]string{
		"challenge_id": startOut.ChallengeID, "code": startOut.Code,
	})
	_ = replay.Body.Close()
	if replay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on OTP replay, got %d", replay.StatusCode)
	}

	// 7. Use session from OTP exchange to inspect GET /api/v1/bot/status & live-disable via PUT /api/v1/settings
	var exBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	// Re-read CSRF via GET /api/v1/auth/me using issued cookie
	meReq, _ := http.NewRequest(http.MethodGet, apiTS.URL+"/api/v1/auth/me", http.NoBody)
	for _, c := range exResp.Cookies() {
		meReq.AddCookie(c)
	}
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/auth/me failed: err=%v", err)
	}
	_ = json.NewDecoder(meResp.Body).Decode(&exBody)
	_ = meResp.Body.Close()

	stReq, _ := http.NewRequest(http.MethodGet, apiTS.URL+"/api/v1/bot/status", http.NoBody)
	for _, c := range exResp.Cookies() {
		stReq.AddCookie(c)
	}
	stResp, err := http.DefaultClient.Do(stReq)
	if err != nil || stResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/bot/status failed: err=%v", err)
	}
	var botSt httpapi.BotStatus
	_ = json.NewDecoder(stResp.Body).Decode(&botSt)
	_ = stResp.Body.Close()
	if !botSt.Running || botSt.BotUsername != "nezia_test_bot" {
		t.Fatalf("unexpected /api/v1/bot/status: %+v", botSt)
	}

	// Live toggle bot off via PUT /api/v1/settings (verifies SetBotReloadHook + WithoutCancel)
	putBody, _ := json.Marshal(map[string]string{tgbot.SettingEnabled: "false"})
	putReq, _ := http.NewRequest(http.MethodPut, apiTS.URL+"/api/v1/settings", bytes.NewReader(putBody))
	putReq.Header.Set("Content-Type", "application/json")
	putReq.Header.Set("X-CSRF-Token", exBody.CSRFToken)
	for _, c := range exResp.Cookies() {
		putReq.AddCookie(c)
	}
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings failed: err=%v", err)
	}
	_ = putResp.Body.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !mgr.Status().Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if mgr.Status().Running {
		t.Fatalf("expected bot stopped asynchronously via SetBotReloadHook after PUT /api/v1/settings")
	}
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do req: %v", err)
	}
	return resp
}
