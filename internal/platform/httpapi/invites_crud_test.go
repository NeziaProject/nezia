// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/httpapi"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

type crudTestEnv struct {
	db     *sqlite.DB
	srv    *httpapi.Server
	ts     *httptest.Server
	node   *domain.Node
	svcTok string
}

func setupCRUDTestServer(t *testing.T) *crudTestEnv {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "nezia.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, _ := auth.GenerateMasterKey()
	sealer, _ := auth.NewSealer(key)

	node := &domain.Node{
		Name:           "eu-entry-1",
		Role:           domain.NodeRoleEntry,
		Status:         domain.NodeStatusActive,
		Endpoint:       "198.51.100.10:51820",
		AgentTokenHash: auth.HashToken("tok-eu"),
		AWGServerConfig: json.RawMessage(`{
			"interface":"awg0",
			"endpoint_host":"198.51.100.10",
			"listen_port":51820,
			"public_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"subnet_prefix":"10.8.1"
		}`),
	}
	if err := db.CreateNode(ctx, node); err != nil {
		t.Fatalf("create node: %v", err)
	}
	const svcTok = "test-service-token-v180"
	srv := httpapi.New(&httpapi.Config{
		BackupDir:    t.TempDir(),
		ServiceToken: svcTok,
		PublicDomain: "vpn.example.test",
	}, db, sealer, plugins.NewBus(), nil)
	srv.SetBotStatusProvider(func() httpapi.BotStatus {
		return httpapi.BotStatus{Enabled: true, Running: true, BotUsername: "nezia_test_bot"}
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &crudTestEnv{db: db, srv: srv, ts: ts, node: node, svcTok: svcTok}
}

func TestInvitesLifecycleAndPublicRedeem(t *testing.T) {
	t.Parallel()
	env := setupCRUDTestServer(t)
	db, ts, node, svcTok := env.db, env.ts, env.node, env.svcTok

	doJSON := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode: %v", err)
			}
		}
		req, err := http.NewRequest(method, ts.URL+path, &buf)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("X-Service-Token", svcTok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do req: %v", err)
		}
		return resp
	}

	// 1. Create single-use invite.
	createResp := doJSON(http.MethodPost, "/api/v1/invites", map[string]any{
		"label":            "Friends",
		"node_id":          node.ID,
		"max_uses":         1,
		"peer_expiry_days": 30,
		"expires_in_hours": 168,
	})
	defer func() { _ = createResp.Body.Close() }()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/invites = %d, want 201", createResp.StatusCode)
	}
	var created struct {
		Invite        domain.Invite `json:"invite"`
		BotUsername   string        `json:"bot_username"`
		PublicBaseURL string        `json:"public_base_url"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	if created.Invite.Code == "" || created.BotUsername != "nezia_test_bot" || created.PublicBaseURL != "https://vpn.example.test" {
		t.Fatalf("unexpected create invite payload: %+v", created)
	}

	// 2. Public GET /invite/{code} renders HTML form with noindex.
	getPage, err := http.Get(ts.URL + "/invite/" + created.Invite.Code + "?lang=ru")
	if err != nil {
		t.Fatalf("GET /invite: %v", err)
	}
	_ = getPage.Body.Close()
	if getPage.StatusCode != http.StatusOK {
		t.Fatalf("GET /invite = %d, want 200", getPage.StatusCode)
	}
	if !strings.Contains(getPage.Header.Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("expected noindex header, got %q", getPage.Header.Get("X-Robots-Tag"))
	}

	// 3. Public POST /invite/{code} provisions peer and 303 redirects to /sub/<token>.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	form := url.Values{"device_name": {"Alice iPhone"}}
	postResp, err := noRedirect.PostForm(ts.URL+"/invite/"+created.Invite.Code+"?lang=en", form)
	if err != nil {
		t.Fatalf("POST /invite: %v", err)
	}
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /invite = %d, want 303", postResp.StatusCode)
	}
	loc := postResp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/sub/") {
		t.Fatalf("expected redirect to /sub/*, got %q", loc)
	}

	// 4. Exhausted invite now returns stealth 404 (no brand/existence oracle).
	postAgain, err := noRedirect.PostForm(ts.URL+"/invite/"+created.Invite.Code, form)
	if err != nil {
		t.Fatalf("POST exhausted /invite: %v", err)
	}
	_ = postAgain.Body.Close()
	if postAgain.StatusCode != http.StatusNotFound {
		t.Fatalf("exhausted POST /invite = %d, want 404", postAgain.StatusCode)
	}

	// 5. Redemptions list contains 1 entry.
	redResp := doJSON(http.MethodGet, "/api/v1/invites/"+created.Invite.ID+"/redemptions", nil)
	defer func() { _ = redResp.Body.Close() }()
	var reds struct {
		Redemptions []domain.InviteRedemption `json:"redemptions"`
	}
	if err := json.NewDecoder(redResp.Body).Decode(&reds); err != nil {
		t.Fatalf("decode redemptions: %v", err)
	}
	if len(reds.Redemptions) != 1 || reds.Redemptions[0].PeerName != "Alice iPhone" {
		t.Fatalf("unexpected redemptions: %+v", reds.Redemptions)
	}

	// 6. Revoke & delete work cleanly.
	revResp := doJSON(http.MethodPost, "/api/v1/invites/"+created.Invite.ID+"/revoke", nil)
	_ = revResp.Body.Close()
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke invite = %d, want 200", revResp.StatusCode)
	}
	delResp := doJSON(http.MethodDelete, "/api/v1/invites/"+created.Invite.ID, nil)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete invite = %d, want 200", delResp.StatusCode)
	}
	if _, err := db.GetInviteByID(context.Background(), created.Invite.ID); err == nil {
		t.Fatal("expected invite to be deleted")
	}
}

func TestUserNodePeerCRUDAndInboxApprovalProvisionsPeer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	env := setupCRUDTestServer(t)
	db, ts, node, svcTok := env.db, env.ts, env.node, env.svcTok

	doJSON := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("X-Service-Token", svcTok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do req: %v", err)
		}
		return resp
	}

	// 1. Create + PATCH user.
	uResp := doJSON(http.MethodPost, "/api/v1/users", map[string]any{
		"username":   "@alice",
		"first_name": "Alice",
	})
	var u domain.User
	_ = json.NewDecoder(uResp.Body).Decode(&u)
	_ = uResp.Body.Close()
	if uResp.StatusCode != http.StatusCreated || u.Username != "alice" {
		t.Fatalf("create user failed: status=%d user=%+v", uResp.StatusCode, u)
	}

	patchUserResp := doJSON(http.MethodPatch, "/api/v1/users/"+u.ID, map[string]any{
		"first_name":  "Alice Updated",
		"telegram_id": 99887766,
		"max_configs": 5,
		"is_admin":    true,
	})
	var uPatched domain.User
	_ = json.NewDecoder(patchUserResp.Body).Decode(&uPatched)
	_ = patchUserResp.Body.Close()
	if patchUserResp.StatusCode != http.StatusOK || uPatched.FirstName != "Alice Updated" ||
		uPatched.TelegramID == nil || *uPatched.TelegramID != 99887766 ||
		uPatched.MaxConfigs == nil || *uPatched.MaxConfigs != 5 || !uPatched.IsAdmin {
		t.Fatalf("PATCH user unexpected: status=%d user=%+v", patchUserResp.StatusCode, uPatched)
	}

	// 2. PATCH node name.
	patchNodeResp := doJSON(http.MethodPatch, "/api/v1/nodes/"+node.ID, map[string]any{
		"name": "eu-entry-renamed",
	})
	var nPatched domain.Node
	_ = json.NewDecoder(patchNodeResp.Body).Decode(&nPatched)
	_ = patchNodeResp.Body.Close()
	if patchNodeResp.StatusCode != http.StatusOK || nPatched.Name != "eu-entry-renamed" {
		t.Fatalf("PATCH node name failed: status=%d node=%+v", patchNodeResp.StatusCode, nPatched)
	}

	// 3. Inbox approval MUST actually provision a peer and link vr.PeerID!
	vr := &domain.VPNRequest{
		UserID:     u.ID,
		Protocol:   domain.ProtocolAWG,
		DeviceType: domain.DeviceStandard,
		Label:      "Alice MacBook",
		Status:     domain.RequestPending,
	}
	if err := db.CreateRequest(ctx, vr); err != nil {
		t.Fatalf("create request: %v", err)
	}
	approveResp := doJSON(http.MethodPatch, "/api/v1/requests/"+vr.ID, map[string]any{
		"status":  "approved",
		"node_id": node.ID,
	})
	var vrUpdated domain.VPNRequest
	_ = json.NewDecoder(approveResp.Body).Decode(&vrUpdated)
	_ = approveResp.Body.Close()
	if approveResp.StatusCode != http.StatusOK || vrUpdated.PeerID == nil || *vrUpdated.PeerID == "" {
		t.Fatalf("expected Inbox approval to provision peer, got status=%d vr=%+v", approveResp.StatusCode, vrUpdated)
	}

	// 4. PATCH peer extend_days sets ExpiresAt ~30 days in the future.
	extResp := doJSON(http.MethodPatch, "/api/v1/peers/"+*vrUpdated.PeerID, map[string]any{
		"extend_days": 30,
	})
	var pUpdated domain.Peer
	_ = json.NewDecoder(extResp.Body).Decode(&pUpdated)
	_ = extResp.Body.Close()
	if extResp.StatusCode != http.StatusOK || pUpdated.ExpiresAt == nil || time.Until(*pUpdated.ExpiresAt) < 29*24*time.Hour {
		t.Fatalf("expected peer ExpiresAt ~30d ahead, got status=%d exp=%v", extResp.StatusCode, pUpdated.ExpiresAt)
	}
}
