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
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestMultiProtocolAdoptXrayFirstAndProvisionBoth(t *testing.T) {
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

	rawSetup := "setup-tok-multi-adopt"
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

	node := &domain.Node{
		Name:           "test-dual",
		Role:           domain.NodeRoleStandalone,
		Engine:         domain.EngineDocker,
		SafeMerge:      true,
		Endpoint:       "198.51.100.77:42262",
		AgentTokenHash: auth.HashToken("tok-dual"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// Simulate real docker ps order where amnezia-xray appears BEFORE amnezia-awg2.
	imported, err := srv.fleet.HandleRegister(ctx, node, &fleet.RegisterInput{
		AgentVersion: "v2.0.0",
		Adopted: []fleet.AdoptedInstanceInput{
			{
				Container:    "amnezia-xray",
				Protocol:     "xray",
				Engine:       "docker",
				ConfigPath:   "/opt/amnezia/xray/server.json",
				Tool:         "xray",
				Version:      "vless",
				ListenPort:   443,
				ServerPubKey: "xrayPubKey123",
				Interface:    map[string]string{"sni": "www.apple.com", "short_id": "ff2a7e60dc642679", "flow": "xtls-rprx-vision"},
				Peers: []fleet.AdoptedPeerInput{
					{PublicKey: "794539ac-abca-4286-925b-592940ecb3f4", ClientName: "New client3", Protocol: "xray", Interface: "amnezia-xray"},
				},
			},
			{
				Container:    "amnezia-awg2",
				Protocol:     "awg",
				Engine:       "docker",
				ConfigPath:   "/opt/amnezia/awg/awg0.conf",
				Tool:         "awg",
				Version:      "3.1",
				ListenPort:   42262,
				ServerPubKey: "awgServerPubKey=",
				SubnetPrefix: "10.8.1",
				Interface: map[string]string{
					"HeaderProtectionKey": "hpk123=",
					"RekeyAfterTime":      "100-120",
					"RandomTrailers":      "on",
					"MagicFutureV4":       "64-128",
				},
				Peers: []fleet.AdoptedPeerInput{
					{PublicKey: "peer1Pub=", AllowedIPs: "10.8.1.1/32", ClientName: "Admin", Protocol: "awg", Interface: "awg0"},
				},
			},
		},
	})
	if err != nil || imported != 2 {
		t.Fatalf("HandleRegister imported=%d err=%v", imported, err)
	}

	reloaded, err := db.GetNodeByID(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetNodeByID: %v", err)
	}
	if len(reloaded.AWGServerConfig) == 0 || len(reloaded.AWGClientParams) == 0 || len(reloaded.XrayServerConfig) == 0 {
		t.Fatalf("expected both AWG and Xray server configs populated; awg=%s xray=%s", reloaded.AWGServerConfig, reloaded.XrayServerConfig)
	}
	var awgParams vpn.AWGParams
	if err = json.Unmarshal(reloaded.AWGClientParams, &awgParams); err != nil {
		t.Fatalf("unmarshal awg params: %v", err)
	}
	if awgParams.RekeyAfterTime != "100-120" {
		t.Fatalf("expected RekeyAfterTime=100-120, got %q", awgParams.RekeyAfterTime)
	}
	if awgParams.ExtraParams["MagicFutureV4"] != "64-128" {
		t.Fatalf("expected MagicFutureV4 in extra_params, got %+v", awgParams.ExtraParams)
	}

	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}
	// Provision new Xray VLESS Reality peer via HTTP API.
	xrRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers", map[string]any{
		"node_id": node.ID, "protocol": "xray", "name": "Laptop Xray",
	}, hdr, cookies)
	var xrBody struct {
		Peer struct {
			Protocol string `json:"protocol"`
		} `json:"peer"`
		VPNURI string `json:"vpn_uri"`
	}
	_ = json.NewDecoder(xrRes.Body).Decode(&xrBody)
	_ = xrRes.Body.Close()
	if xrRes.StatusCode != http.StatusCreated || xrBody.Peer.Protocol != "xray" || !strings.HasPrefix(xrBody.VPNURI, "vless://") {
		t.Fatalf("unexpected xray create response: status=%d body=%+v", xrRes.StatusCode, xrBody)
	}
	if !strings.Contains(xrBody.VPNURI, "pbk=xrayPubKey123") || !strings.Contains(xrBody.VPNURI, "sni=www.apple.com") {
		t.Fatalf("vless URI missing reality params: %s", xrBody.VPNURI)
	}
}
