// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestDomainValidationAndPublicSubOnlyMiddleware(t *testing.T) {
	t.Parallel()

	if got := normalizeDomainInput(" https://MyVPN.dedyn.io:443/sub/abc "); got != "myvpn.dedyn.io" {
		t.Fatalf("normalizeDomainInput = %q, want myvpn.dedyn.io", got)
	}
	if !isValidPublicDomain("myvpn.dedyn.io") || !isValidPublicDomain("node.duckdns.org") {
		t.Fatal("expected valid public domains")
	}
	for _, bad := range []string{"198.51.100.1", "localhost", "box.local", "bad domain", "a"} {
		if isValidPublicDomain(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	if warns := domainProviderWarnings("198-51-100-1.nip.io"); len(warns) == 0 {
		t.Fatal("expected rate-limit warning for nip.io")
	}
	if hint := domainProviderHint("myvpn.dedyn.io"); hint == "" {
		t.Fatal("expected PSL hint for dedyn.io")
	}

	srv := &Server{}
	protected := srv.publicSubOnlyMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		path   string
		remote string
		xff    string
		want   int
	}{
		{"/sub/tok123", "198.51.100.5:41234", "", http.StatusOK},
		{"/sub/tok123/conf", "198.51.100.5:41234", "", http.StatusOK},
		{"/invite/code123", "198.51.100.5:41234", "", http.StatusOK},
		{"/sub/", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/invite/", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/sub/a/b", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/sub/../api/v1/auth/login", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/health", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/api/v1/health", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/api/v1/peers", "198.51.100.5:41234", "", http.StatusNotFound},
		{"/", "10.200.10.2:41234", "", http.StatusOK},
		{"/api/v1/peers", "100.64.0.5:41234", "", http.StatusNotFound},
		{"/api/v1/peers", "127.0.0.1:41234", "", http.StatusOK},
		{"/api/v1/peers", "127.0.0.1:41234", "198.51.100.99", http.StatusNotFound},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, http.NoBody)
		req.RemoteAddr = tc.remote
		if tc.xff != "" {
			req.Header.Set("X-Forwarded-For", tc.xff)
		}
		rec := httptest.NewRecorder()
		protected.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("path=%s remote=%s xff=%s got=%d want=%d", tc.path, tc.remote, tc.xff, rec.Code, tc.want)
		}
	}

	// Verify :80 strict redirect blocks open redirect on foreign Host / raw IP.
	redir := strictHTTPSRedirectHandler("example.test")
	badReq := httptest.NewRequest(http.MethodGet, "/test", http.NoBody)
	badReq.Host = "evil.example"
	badRec := httptest.NewRecorder()
	redir.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on mismatched Host, got %d", badRec.Code)
	}
	okReq := httptest.NewRequest(http.MethodGet, "/sub/abc", http.NoBody)
	okReq.Host = "example.test"
	okRec := httptest.NewRecorder()
	redir.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusMovedPermanently || okRec.Header().Get("Location") != "https://example.test/sub/abc" {
		t.Fatalf("unexpected valid redirect: code=%d loc=%q", okRec.Code, okRec.Header().Get("Location"))
	}
}

func TestDomainSettingsAPIApplyAndRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := New(&Config{MTLSAddr: "198.51.100.42:8443"}, db, nil, nil, nil)
	restarted := make(chan struct{}, 1)
	srv.SetRestartHook(func() {
		select {
		case restarted <- struct{}{}:
		default:
		}
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	rawSetup := "setup-tok-domain-test"
	if err = db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: auth.HashToken(rawSetup),
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateSetupToken: %v", err)
	}
	setupRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/setup/complete", map[string]string{
		"token": rawSetup, "username": "admin", "password": "strong-password-123",
	}, nil, nil)
	var setupBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(setupRes.Body).Decode(&setupBody)
	cookies := setupRes.Cookies()
	_ = setupRes.Body.Close()
	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}

	getRes := doJSON(t, http.MethodGet, ts.URL+"/api/v1/settings/domain", nil, hdr, cookies)
	var st struct {
		ServerIP     string `json:"server_ip"`
		CertStatus   string `json:"cert_status"`
		LoopbackAddr string `json:"loopback_addr"`
		SSHTunnelCmd string `json:"ssh_tunnel_cmd"`
	}
	_ = json.NewDecoder(getRes.Body).Decode(&st)
	_ = getRes.Body.Close()
	if getRes.StatusCode != http.StatusOK || st.ServerIP != "198.51.100.42" || st.CertStatus != "disabled" {
		t.Fatalf("unexpected domain status: code=%d %+v", getRes.StatusCode, st)
	}
	if st.LoopbackAddr == "" || !strings.Contains(st.SSHTunnelCmd, "198.51.100.42") {
		t.Fatalf("expected Control Plane access metadata in domain settings, got %+v", st)
	}

	applyRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/settings/domain/apply", map[string]any{
		"domain":          "https://myvpn.dedyn.io/",
		"public_sub_only": true,
	}, hdr, cookies)
	var appBody struct {
		OK               bool   `json:"ok"`
		Domain           string `json:"domain"`
		PublicSubOnly    bool   `json:"public_sub_only"`
		RestartScheduled bool   `json:"restart_scheduled"`
	}
	_ = json.NewDecoder(applyRes.Body).Decode(&appBody)
	_ = applyRes.Body.Close()
	if applyRes.StatusCode != http.StatusOK || !appBody.OK || appBody.Domain != "myvpn.dedyn.io" || !appBody.PublicSubOnly || !appBody.RestartScheduled {
		t.Fatalf("unexpected apply response: code=%d %+v", applyRes.StatusCode, appBody)
	}
	pubURL, _ := db.GetSetting(ctx, "public_base_url")
	if pubURL == nil || pubURL.Value != "https://myvpn.dedyn.io" {
		t.Fatalf("expected public_base_url auto-updated, got %+v", pubURL)
	}
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected restart hook to be triggered")
	}
}
