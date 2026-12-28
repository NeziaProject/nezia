// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestRemoteLoginFleetStatusAndPeerExport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Token") != "test-token" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/nodes":
			_, _ = w.Write([]byte(`{"nodes":[{"id":"n1","name":"nl-home","role":"standalone","engine":"userspace","status":"active","agent_version":"1.12.0","is_control_plane":true,"peer_count":3}]}`))
		case "/api/v1/peers":
			_, _ = w.Write([]byte(`{"peers":[{"id":"p1-abcd","name":"Work Laptop","node_name":"nl-home","allowed_ips":"10.8.1.2/32","status":"active"}],"total":1}`))
		case "/api/v1/peers/p1-abcd":
			_, _ = w.Write([]byte(`{"peer":{"id":"p1-abcd","name":"Work Laptop"},"vpn_uri":"vpn://test-uri","client_conf":"[Interface]\nPrivateKey = k\n"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctxFile := filepath.Join(t.TempDir(), "context.yaml")
	t.Setenv("NEZIA_CONTEXT_PATH", ctxFile)

	var out, errBuf bytes.Buffer
	if code := RunLogin([]string{srv.URL, "-token", "test-token", "-context", ctxFile}, &out, &errBuf); code != 0 {
		t.Fatalf("RunLogin failed (code=%d): out=%s err=%s", code, out.String(), errBuf.String())
	}
	info, err := os.Stat(ctxFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("context.yaml mode = %v err=%v, want 0600", info, err)
	}

	out.Reset()
	errBuf.Reset()
	if code := RunFleet([]string{"status", "-json"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunFleet status failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"nl-home"`) {
		t.Fatalf("unexpected fleet status JSON: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunFleet([]string{"status"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunFleet status (human) failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "◆ NEZIA Fleet Status") || strings.Contains(out.String(), "NEZIA Nezia") {
		t.Fatalf("N-10 banner mismatch: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunPeer([]string{"list"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunPeer list failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "node=nl-home") {
		t.Fatalf("N-8 peer list missing node_name: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunPeer([]string{"export", "Work Laptop", "-format", "vpn-uri"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunPeer export failed: code=%d err=%s", code, errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "vpn://test-uri" {
		t.Fatalf("got %q, want vpn://test-uri", out.String())
	}
}

func TestAtomicBootstrapOptionsAndPromoteServiceToken(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(dir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	node := &domain.Node{Name: "nl-home", Role: domain.NodeRoleStandalone, Status: domain.NodeStatusActive, Engine: domain.EngineUserspace}
	if cErr := db.CreateNode(ctx, node); cErr != nil {
		t.Fatal(cErr)
	}
	_ = db.Close()

	if qErr := queueAtomicBootstrapOptions(ctx, dir, node.ID, "awg0", 5559, "198.51.100.10, 203.0.113.0/24"); qErr != nil {
		t.Fatalf("queueAtomicBootstrapOptions: %v", qErr)
	}

	db, err = sqlite.Open(ctx, filepath.Join(dir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	aclRaw, err := db.GetSetting(ctx, fleet.PendingInterfaceACLKey(node.ID, "awg0"))
	if err != nil || !strings.Contains(aclRaw.Value, "198.51.100.10/32") {
		t.Fatalf("expected normalized pending ACL, got %+v err=%v", aclRaw, err)
	}
	sshRaw, err := db.GetSetting(ctx, fleet.SSHHardenSettingKey(node.ID))
	if err != nil {
		t.Fatalf("expected SSH harden setting: %v", err)
	}
	var spec fleet.SSHHardenSpec
	if uErr := json.Unmarshal([]byte(sshRaw.Value), &spec); uErr != nil || spec.SSHPort != 5559 {
		t.Fatalf("unexpected SSH harden spec: %+v err=%v", spec, uErr)
	}
	_ = db.Close()

	serveEnv := filepath.Join(dir, "serve.env")
	if wErr := os.WriteFile(serveEnv, []byte("NEZIA_LOOPBACK_ADDR=127.0.0.1:8000\n"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	res, err := PromoteControlPlaneWithOptions(ctx, dir, &PromoteOptions{
		MTLSAddr:           "auto:8443",
		EnsureServiceToken: true,
		ServeEnvPath:       serveEnv,
	})
	if err != nil {
		t.Fatalf("PromoteControlPlaneWithOptions: %v", err)
	}
	if !res.EnsuredServiceToken || !strings.HasSuffix(res.MTLSAddr, ":8443") {
		t.Fatalf("unexpected promote result: %+v", res)
	}
}
