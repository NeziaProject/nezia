// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestFleetWatchdogOfflineOnlineAndReconcileRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	bus := plugins.NewBus()
	ch, unsub := bus.Subscribe(32)
	defer unsub()

	svc := &fleet.Service{Store: db, Bus: bus}
	stale := time.Now().UTC().Add(-5 * time.Minute)
	node := &domain.Node{
		Name:            "edge-watchdog",
		Role:            domain.NodeRoleStandalone,
		Status:          domain.NodeStatusActive,
		Engine:          domain.EngineKernel,
		PollIntervalSec: 30,
		LastSeenAt:      &stale,
		AgentTokenHash:  auth.HashToken("tok-watchdog"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// 1. Watchdog detects silent node -> marks offline & emits node.offline
	if got := svc.CheckOfflineNodes(ctx, time.Now().UTC()); got != 1 {
		t.Fatalf("CheckOfflineNodes = %d, want 1", got)
	}
	updated, _ := db.GetNodeByID(ctx, node.ID)
	if updated.Status != domain.NodeStatusOffline {
		t.Fatalf("node.Status = %s, want offline", updated.Status)
	}
	expectBusEvent(t, ch, "node.offline")

	// 2. Node reconnects -> marks active & emits node.online
	if err = svc.HandleReport(ctx, updated, &fleet.ReportInput{
		ReconciledGeneration: 1,
		Health:               "healthy",
		Audit:                json.RawMessage(`{"score":"optimal"}`),
	}); err != nil {
		t.Fatalf("HandleReport online: %v", err)
	}
	expectBusEvent(t, ch, "node.online")
	expectBusEvent(t, ch, "node.report")

	// 3. Reconcile error -> edge-triggered node.reconcile_error, then recovery -> node.reconcile_recovered
	updated, _ = db.GetNodeByID(ctx, node.ID)
	_ = svc.HandleReport(ctx, updated, &fleet.ReportInput{
		ReconciledGeneration: 1,
		Health:               "error",
		ProvisioningResults:  json.RawMessage(`[{"generation":2,"ok":false,"detail":"agent self-update: rofs"}]`),
		Audit:                json.RawMessage(`{"score":"warning"}`),
	})
	expectBusEvent(t, ch, "agent.upgrade_failed")
	expectBusEvent(t, ch, "node.reconcile_error")
	expectBusEvent(t, ch, "node.audit_warn")
	expectBusEvent(t, ch, "node.report")

	// Second error heartbeat must NOT spam node.reconcile_error again
	updated, _ = db.GetNodeByID(ctx, node.ID)
	_ = svc.HandleReport(ctx, updated, &fleet.ReportInput{
		ReconciledGeneration: 1,
		Health:               "error",
		Audit:                json.RawMessage(`{"score":"warning"}`),
	})
	expectBusEvent(t, ch, "node.report")

	// Healthy heartbeat emits node.reconcile_recovered
	updated, _ = db.GetNodeByID(ctx, node.ID)
	_ = svc.HandleReport(ctx, updated, &fleet.ReportInput{
		ReconciledGeneration: 2,
		Health:               "healthy",
		Audit:                json.RawMessage(`{"score":"optimal"}`),
	})
	expectBusEvent(t, ch, "node.reconcile_recovered")
	expectBusEvent(t, ch, "node.report")
}

func TestHardenNodeSSHEndpointQueuesDesiredState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := New(&Config{}, db, nil, nil, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	rawSetup := "setup-tok-ssh-harden"
	_ = db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: auth.HashToken(rawSetup),
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	})
	setupRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/setup/complete", map[string]string{
		"token": rawSetup, "username": "admin", "password": "strong-password-123",
	}, nil, nil)
	var setupBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(setupRes.Body).Decode(&setupBody)
	cookies := setupRes.Cookies()
	_ = setupRes.Body.Close()

	node := &domain.Node{
		Name:           "ssh-node",
		Role:           domain.NodeRoleStandalone,
		Engine:         domain.EngineKernel,
		AgentTokenHash: auth.HashToken("tok-ssh-node"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}
	badRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/harden-ssh", map[string]any{
		"disable_password_auth": true,
		"authorized_key":        "not-a-valid-key",
	}, hdr, cookies)
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ssh key, got %d", badRes.StatusCode)
	}

	okRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/harden-ssh", map[string]any{
		"disable_password_auth": true,
		"ssh_port":              5559,
		"authorized_key":        "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test@nezia",
	}, hdr, cookies)
	_ = okRes.Body.Close()
	if okRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid harden-ssh, got %d", okRes.StatusCode)
	}

	fresh, _ := db.GetNodeByID(ctx, node.ID)
	ds, _, err := srv.fleet.BuildDesiredState(ctx, fresh)
	if err != nil {
		t.Fatalf("BuildDesiredState: %v", err)
	}
	if ds.HardenSSH == nil || !ds.HardenSSH.DisablePasswordAuth || ds.HardenSSH.SSHPort != 5559 {
		t.Fatalf("unexpected ds.HardenSSH: %+v", ds.HardenSSH)
	}
}

func expectBusEvent(t *testing.T, ch <-chan plugins.Event, wantType string) {
	t.Helper()
	select {
	case ev := <-ch:
		if ev.Type != wantType {
			t.Fatalf("got bus event %q (%s), want %q", ev.Type, ev.Message, wantType)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for bus event %q", wantType)
	}
}
