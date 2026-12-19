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

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/delivery"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestAmnisSubJSONv2FailoverS2SAndETag304(t *testing.T) {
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

	owner := &domain.User{Username: "router-owner"}
	if err = db.CreateUser(ctx, owner); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	node := &domain.Node{
		Name:           "exit-nl-1",
		Role:           domain.NodeRoleExit,
		Status:         domain.NodeStatusActive,
		Endpoint:       "198.51.100.10:5559",
		AgentTokenHash: auth.HashToken("tok-amnis"),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	relay := &domain.RelayForward{
		TargetNodeID: node.ID,
		Protocol:     domain.RelayProtoUDP,
		ListenHost:   "203.0.113.20",
		ListenPort:   44321,
		TargetPort:   5559,
		Region:       "RU",
		Label:        "RU Relay",
		IsDefault:    true,
		Enabled:      true,
	}
	if err = db.CreateRelay(ctx, relay); err != nil {
		t.Fatalf("CreateRelay: %v", err)
	}

	params := &vpn.AWGParams{
		EndpointHost:    "198.51.100.10",
		ListenPort:      5559,
		ServerPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		SubnetPrefix:    "10.8.0.0/24",
		MTU:             vpn.RouterDefaultMTU,
	}
	kp, err := vpn.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	conf, err := vpn.RenderClientConf(params, kp.PrivateKey, "", "10.8.0.2/32", true)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	uri, err := vpn.BuildAmneziaVPNURI(params, conf, kp.PrivateKey, "", "10.8.0.2/32", "Home Keenetic")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI: %v", err)
	}

	peer := &domain.Peer{
		UserID:      owner.ID,
		NodeID:      node.ID,
		Protocol:    domain.ProtocolAWG,
		ClientID:    kp.PublicKey,
		Name:        "Home Keenetic",
		Status:      domain.PeerStatusActive,
		DeviceType:  domain.DeviceRouter,
		PublicKey:   kp.PublicKey,
		AllowedIPs:  "10.8.0.2/32",
		RoutedCIDRs: "192.168.50.0/24, 10.77.0.0/16",
		VPNURI:      uri,
		RawConf:     conf,
	}
	if err = db.CreatePeer(ctx, peer); err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	rawTok, _, err := srv.delivery.IssueOrRotate(ctx, peer.ID, "admin", 24)
	if err != nil {
		t.Fatalf("IssueOrRotate: %v", err)
	}

	// 1. Fetch JSON v2 via ?format=json
	resp, err := http.Get(ts.URL + "/sub/" + rawTok + "?format=json")
	if err != nil {
		t.Fatalf("GET /sub: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header on /sub response")
	}

	var payload delivery.Payload
	if err = json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.SchemaVersion != delivery.SchemaVersionV2 || payload.CascadeMode != "cascade" {
		t.Fatalf("unexpected schema/cascade: %+v", payload)
	}
	if payload.Amnis == nil || payload.Amnis.MTU != vpn.RouterDefaultMTU || payload.Amnis.KeepaliveSec != vpn.RouterKeepaliveSec {
		t.Fatalf("unexpected amnis metadata: %+v", payload.Amnis)
	}
	if len(payload.Amnis.FailoverEndpoints) != 2 || payload.Amnis.FailoverEndpoints[0] != "203.0.113.20:44321" || payload.Amnis.FailoverEndpoints[1] != "198.51.100.10:5559" {
		t.Fatalf("unexpected failover endpoints: %+v", payload.Amnis.FailoverEndpoints)
	}
	if len(payload.Amnis.Commands.S2SRoutes) != 2 || !strings.Contains(payload.Amnis.Commands.S2SRoutes[0], "192.168.50.0/24") {
		t.Fatalf("unexpected S2S commands: %+v", payload.Amnis.Commands.S2SRoutes)
	}
	if !strings.Contains(payload.Amnis.Commands.AddSub, "/sub/"+rawTok) || !strings.Contains(payload.Amnis.Commands.FailoverSet, "relay_fallback") {
		t.Fatalf("missing Amnis CLI commands: %+v", payload.Amnis.Commands)
	}

	// 2. Conditional GET with ETag returns 304 Not Modified
	req304, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/sub/"+rawTok+"?format=json", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req304.Header.Set("If-None-Match", etag)
	res304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("GET 304: %v", err)
	}
	_ = res304.Body.Close()
	if res304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", res304.StatusCode)
	}
}
