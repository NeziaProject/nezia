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
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestParallelLegacyAndAWG31CutoverAndScriptGen(t *testing.T) {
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

	rawSetup := "setup-tok-legacy-cutover"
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

	node := &domain.Node{
		Name:           "dual-legacy",
		Role:           domain.NodeRoleStandalone,
		Engine:         domain.EngineKernel,
		SafeMerge:      true,
		Endpoint:       "198.51.100.88:44820",
		AgentTokenHash: auth.HashToken("tok-dual-leg"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// Register node with 2 parallel host AWG interfaces: awg-legacy (2.0) + awg0 (3.1-mode-a).
	if _, err = srv.fleet.HandleRegister(ctx, node, &fleet.RegisterInput{
		AgentVersion: "v2.0.0",
		Adopted: []fleet.AdoptedInstanceInput{
			{
				Container:    "host",
				Protocol:     "awg",
				Engine:       "kernel",
				ConfigPath:   "/etc/amnezia/amneziawg/awg-legacy.conf",
				Tool:         "awg",
				Version:      "2.0",
				ListenPort:   51820,
				ServerPubKey: "legacyPub=",
				SubnetPrefix: "10.8.0",
				Interface:    map[string]string{"Jc": "4", "S1": "15", "S2": "20", "S3": "10", "S4": "10"},
				Peers: []fleet.AdoptedPeerInput{
					{PublicKey: "oldPeer1=", AllowedIPs: "10.8.0.2/32", ClientName: "Mom iPhone", Protocol: "awg", Interface: "awg-legacy"},
					{PublicKey: "oldPeer2=", AllowedIPs: "10.8.0.3/32", ClientName: "Dad Laptop", Protocol: "awg", Interface: "awg-legacy"},
				},
			},
			{
				Container:    "host",
				Protocol:     "awg",
				Engine:       "kernel",
				ConfigPath:   "/etc/amnezia/amneziawg/awg0.conf",
				Tool:         "awg",
				Version:      "3.1",
				ListenPort:   44820,
				ServerPubKey: "modernPub=",
				SubnetPrefix: "10.9.31",
				Interface: map[string]string{
					"HeaderProtectionKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
					"S1":                  "12", "S2": "12", "S3": "12", "S4": "12",
				},
			},
		},
	}); err != nil {
		t.Fatalf("HandleRegister: %v", err)
	}

	// 1. Verify /system/updates reports has_legacy=true AND has_modern_target=true
	updRes := doJSON(t, http.MethodGet, ts.URL+"/api/v1/system/updates", nil, hdr, cookies)
	var updBody struct {
		HasLegacy bool `json:"has_legacy"`
		Nodes     []struct {
			HasLegacy       bool   `json:"has_legacy"`
			HasModernTarget bool   `json:"has_modern_target"`
			ModernInterface string `json:"modern_interface"`
		} `json:"nodes"`
	}
	_ = json.NewDecoder(updRes.Body).Decode(&updBody)
	_ = updRes.Body.Close()
	if !updBody.HasLegacy || len(updBody.Nodes) != 1 || !updBody.Nodes[0].HasModernTarget || updBody.Nodes[0].ModernInterface != "awg0" {
		t.Fatalf("unexpected updates legacy view: %+v", updBody)
	}

	// 2. Verify AWG 3.1+ script generator rejects lone <r 64> and accepts valid <b 0x...>
	badI1 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/awg31-upgrade-script", map[string]any{
		"mode": "parallel", "i1": "<r 64>",
	}, hdr, cookies)
	_ = badI1.Body.Close()
	if badI1.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for lone <r 64>, got %d", badI1.StatusCode)
	}
	okPlan := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/awg31-upgrade-script", map[string]any{
		"mode": "parallel", "interface_name": "awg-31", "listen_port": 44821, "subnet_prefix": "10.9.32",
		"i1": "<b 0xc00000000108deadbeef><r 32>",
	}, hdr, cookies)
	var planBody struct {
		Script string `json:"script"`
	}
	_ = json.NewDecoder(okPlan.Body).Decode(&planBody)
	_ = okPlan.Body.Close()
	if okPlan.StatusCode != http.StatusOK || !strings.Contains(planBody.Script, "HeaderProtectionKey =") {
		t.Fatalf("unexpected script gen: status=%d script=%s", okPlan.StatusCode, planBody.Script)
	}

	// 3. Phase 1: Soft parallel migrate -> creates 2 new AWG 3.1+ peers with share texts
	m1 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/migrate-legacy", map[string]any{
		"legacy_interface": "awg-legacy", "disable_legacy": false,
	}, hdr, cookies)
	var m1Body fleet.MigrateLegacySummary
	_ = json.NewDecoder(m1.Body).Decode(&m1Body)
	_ = m1.Body.Close()
	if m1.StatusCode != http.StatusOK || m1Body.Migrated != 2 || len(m1Body.Deliveries) != 2 {
		t.Fatalf("phase 1 migrate failed: status=%d body=%+v", m1.StatusCode, m1Body)
	}

	// 4. Phase 2: Disable legacy peers -> disables 2 legacy peers & returns shutdown command
	m2 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/migrate-legacy", map[string]any{
		"legacy_interface": "awg-legacy", "disable_legacy": true,
	}, hdr, cookies)
	var m2Body fleet.MigrateLegacySummary
	_ = json.NewDecoder(m2.Body).Decode(&m2Body)
	_ = m2.Body.Close()
	if m2.StatusCode != http.StatusOK || m2Body.DisabledLegacy != 2 || !strings.Contains(m2Body.DisableCmd, "awg-quick@awg-legacy") {
		t.Fatalf("phase 2 disable failed: status=%d body=%+v", m2.StatusCode, m2Body)
	}
}
