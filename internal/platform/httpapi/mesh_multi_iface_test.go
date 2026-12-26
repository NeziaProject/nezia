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

func TestMultiInterfaceModesReadOnlyMeshAndSplitRoamProvision(t *testing.T) {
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

	rawSetup := "setup-tok-mesh-test"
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
		Name:           "nl-roam-hub",
		Role:           domain.NodeRoleStandalone,
		Engine:         domain.EngineKernel,
		Endpoint:       "198.51.100.10:42791",
		AgentTokenHash: auth.HashToken("tok-roam-hub"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// Register 3 interfaces: awg-home (primary), awg-roam (safe_merge/roam), awg-proxy (readonly/infra)
	_, err = srv.fleet.HandleRegister(ctx, node, &fleet.RegisterInput{
		AgentVersion: "v1.6.0",
		Adopted: []fleet.AdoptedInstanceInput{
			{
				Container: "host", Protocol: "awg", Engine: "kernel",
				ConfigPath: "/etc/amnezia/amneziawg/awg-home.conf", Tool: "awg", Version: "3.1",
				ListenPort: 42791, ServerPubKey: "HomePubKey111111111111111111111111111111111=", SubnetPrefix: "10.200.10",
				Interface: map[string]string{"HeaderProtectionKey": "hpk-home", "S1": "12", "S2": "12", "S3": "12", "S4": "12"},
				Peers:     []fleet.AdoptedPeerInput{{PublicKey: "RouterPubKey1111111111111111111111111111111=", AllowedIPs: "10.200.10.2/32, 192.168.1.0/24", ClientName: "home-router"}},
			},
			{
				Container: "host", Protocol: "awg", Engine: "kernel",
				ConfigPath: "/etc/amnezia/amneziawg/awg-roam.conf", Tool: "awg", Version: "3.1",
				ListenPort: 36483, ServerPubKey: "RoamPubKey111111111111111111111111111111111=", SubnetPrefix: "10.200.20",
				Interface: map[string]string{"HeaderProtectionKey": "hpk-roam", "S1": "12", "S2": "12", "S3": "12", "S4": "12"},
			},
			{
				Container: "host", Protocol: "awg", Engine: "kernel",
				ConfigPath: "/etc/amnezia/amneziawg/awg-proxy.conf", Tool: "awg", Version: "3.1",
				ListenPort: 48219, ServerPubKey: "ProxyPubKey11111111111111111111111111111111=", SubnetPrefix: "10.200.30",
				Interface: map[string]string{"HeaderProtectionKey": "hpk-proxy"},
			},
		},
	})
	if err != nil {
		t.Fatalf("HandleRegister: %v", err)
	}

	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}

	// 1. Read-only awg-proxy must reject peer creation and be excluded from DesiredState.Containers
	roRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers", map[string]any{
		"node_id": node.ID, "interface_name": "awg-proxy", "name": "blocked-peer", "device_type": "standard",
	}, hdr, cookies)
	_ = roRes.Body.Close()
	if roRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 creating peer on readonly interface, got %d", roRes.StatusCode)
	}

	// 2. Save Roam/Home LAN mesh policy via PUT /mesh
	meshRes := doJSON(t, http.MethodPut, ts.URL+"/api/v1/nodes/"+node.ID+"/mesh", map[string]any{
		"mss_clamping": true,
		"p2p_ifaces":   []string{"awg-roam"},
		"bridges": []map[string]any{{
			"from_iface": "awg-roam",
			"to_iface":   "awg-home",
			"dest_cidrs": []string{"192.168.1.0/24"},
		}},
	}, hdr, cookies)
	_ = meshRes.Body.Close()
	if meshRes.StatusCode != http.StatusOK {
		t.Fatalf("PUT /mesh status = %d, want 200", meshRes.StatusCode)
	}

	// 3. Provision a Split Roam peer on awg-roam -> inherits awg-roam port 36483 & AllowedIPs 10.200.20.0/24, 192.168.1.0/24
	peerRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers", map[string]any{
		"node_id":        node.ID,
		"interface_name": "awg-roam",
		"name":           "laptop-roam",
		"device_type":    "standard",
		"tunnel_mode":    "split",
	}, hdr, cookies)
	defer func() { _ = peerRes.Body.Close() }()
	if peerRes.StatusCode != http.StatusCreated {
		t.Fatalf("POST /peers split roam status = %d, want 201", peerRes.StatusCode)
	}
	var created struct {
		Peer struct {
			ID            string `json:"id"`
			InterfaceName string `json:"interface_name"`
		} `json:"peer"`
	}
	_ = json.NewDecoder(peerRes.Body).Decode(&created)
	if created.Peer.InterfaceName != "awg-roam" {
		t.Fatalf("peer.InterfaceName = %q, want awg-roam", created.Peer.InterfaceName)
	}
	storedPeer, err := db.GetPeerByID(ctx, created.Peer.ID)
	if err != nil {
		t.Fatalf("GetPeerByID: %v", err)
	}
	for _, want := range []string{"Endpoint = 198.51.100.10:36483", "AllowedIPs = 10.200.20.0/24, 192.168.1.0/24", "HeaderProtectionKey = hpk-roam"} {
		if !strings.Contains(storedPeer.RawConf, want) {
			t.Fatalf("split roam conf missing %q:\n%s", want, storedPeer.RawConf)
		}
	}

	// 4. DesiredState includes awg-home + awg-roam + MeshPolicy, and skips readonly awg-proxy
	fresh, _ := db.GetNodeByID(ctx, node.ID)
	ds, _, err := srv.fleet.BuildDesiredState(ctx, fresh)
	if err != nil {
		t.Fatalf("BuildDesiredState: %v", err)
	}
	if len(ds.Containers) != 2 {
		t.Fatalf("DesiredState.Containers len = %d, want 2 (awg-home & awg-roam only)", len(ds.Containers))
	}
	if ds.MeshPolicy == nil || !ds.MeshPolicy.MSSClamping || len(ds.MeshPolicy.Bridges) != 1 {
		t.Fatalf("unexpected ds.MeshPolicy: %+v", ds.MeshPolicy)
	}

	// 5. Switch awg-proxy from readonly to safe_merge via PATCH /interfaces/awg-proxy
	patchRes := doJSON(t, http.MethodPatch, ts.URL+"/api/v1/nodes/"+node.ID+"/interfaces/awg-proxy", map[string]string{
		"manage_mode":  "safe_merge",
		"network_role": "infra",
	}, hdr, cookies)
	_ = patchRes.Body.Close()
	if patchRes.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /interfaces/awg-proxy status = %d, want 200", patchRes.StatusCode)
	}
}
