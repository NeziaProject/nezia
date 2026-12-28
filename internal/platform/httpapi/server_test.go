// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func newTestServer(t *testing.T) (srv *Server, db *sqlite.DB, ts *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, err := auth.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	sealer, err := auth.NewSealer(key)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	srv = New(&Config{
		PKIDir:    filepath.Join(dir, "pki"),
		BackupDir: filepath.Join(dir, "backups"),
	}, db, sealer, plugins.NewBus(), nil)
	ts = httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, db, ts
}

func doJSON(t *testing.T, method, url string, body any, headers map[string]string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func TestEndToEndSetupAuthCSRFTOTPAndAgentDelivery(t *testing.T) {
	t.Parallel()
	srv, db, ts := newTestServer(t)

	// 1. Setup token & initial admin creation
	rawSetup := "setup-secret-token-value-12345"
	if err := db.CreateSetupToken(context.Background(), &domain.SetupToken{
		TokenHash: auth.HashToken(rawSetup),
		ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateSetupToken: %v", err)
	}

	resp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/setup/complete", map[string]string{
		"token": rawSetup, "username": "admin", "password": "super-secret-password",
	}, nil, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup complete status=%d", resp.StatusCode)
	}
	var setupOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&setupOut)
	cookies := resp.Cookies()
	if setupOut.CSRFToken == "" || len(cookies) == 0 {
		t.Fatal("expected session cookie and csrf_token")
	}

	// 2. CSRF protection blocks state-changing requests without X-CSRF-Token
	noCSRF := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/enrol", map[string]any{"name": "exit-1"}, nil, cookies)
	_ = noCSRF.Body.Close()
	if noCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", noCSRF.StatusCode)
	}

	hdr := map[string]string{csrfHeaderName: setupOut.CSRFToken}

	// 3. TOTP enroll, enable, login & anti-replay check
	enrResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/auth/totp/enroll", nil, hdr, cookies)
	var totpOut struct {
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(enrResp.Body).Decode(&totpOut)
	_ = enrResp.Body.Close()
	code, _ := auth.ComputeTOTP(totpOut.Secret, time.Now().UTC())
	enResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/auth/totp/enable", map[string]string{"code": code}, hdr, cookies)
	_ = enResp.Body.Close()
	if enResp.StatusCode != http.StatusOK {
		t.Fatalf("totp enable status=%d", enResp.StatusCode)
	}
	login1 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "super-secret-password", "totp_code": code,
	}, nil, nil)
	_ = login1.Body.Close()
	if login1.StatusCode != http.StatusOK {
		t.Fatalf("first TOTP login status=%d", login1.StatusCode)
	}
	loginReplay := doJSON(t, http.MethodPost, ts.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin", "password": "super-secret-password", "totp_code": code,
	}, nil, nil)
	_ = loginReplay.Body.Close()
	if loginReplay.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on TOTP replay, got %d", loginReplay.StatusCode)
	}

	// 4. Enrol node -> Agent register (adopt-v1) -> DesiredState ETag 304 -> Amnis Router Peer -> Relay -> /sub JSON v2
	nodeResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/enrol", map[string]any{
		"name": "eu-exit-1", "role": "exit", "engine": "kernel",
		"endpoint": "198.51.100.10:45921", "safe_merge": true,
	}, hdr, cookies)
	var enrolOut struct {
		Node       domain.Node `json:"node"`
		AgentToken string      `json:"agent_token"`
	}
	_ = json.NewDecoder(nodeResp.Body).Decode(&enrolOut)
	_ = nodeResp.Body.Close()
	if nodeResp.StatusCode != http.StatusCreated || enrolOut.AgentToken == "" {
		t.Fatalf("enrol node status=%d", nodeResp.StatusCode)
	}

	srvKP, _ := vpn.GenerateKeyPair()
	hpk, _ := vpn.GenerateSymmetricKey()
	agentHdr := map[string]string{"X-Node-Token": enrolOut.AgentToken}
	regResp := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/register", map[string]any{
		"agent_version": "v2.0.0",
		"adopted": []map[string]any{{
			"container": "host", "protocol": "awg", "engine": "kernel",
			"config_path": "/etc/amnezia/amneziawg/awg0.conf", "tool": "awg", "version": "3.1",
			"listen_port": 45921, "server_public_key": srvKP.PublicKey, "subnet_prefix": "10.8.1",
			"interface": map[string]string{"HeaderProtectionKey": hpk, "S1": "41", "S2": "41", "S3": "41", "S4": "41"},
			"peers":     []map[string]any{{"public_key": "adopted-pub-1", "allowed_ips": "10.8.1.2/32", "client_name": "Legacy Phone"}},
		}},
	}, agentHdr, nil)
	_ = regResp.Body.Close()
	if regResp.StatusCode != http.StatusOK {
		t.Fatalf("agent register status=%d", regResp.StatusCode)
	}

	// Desired state + ETag 304
	ds1 := doJSON(t, http.MethodGet, ts.URL+"/agent/v1/desired-state", nil, agentHdr, nil)
	etag := ds1.Header.Get("ETag")
	_ = ds1.Body.Close()
	if ds1.StatusCode != http.StatusOK || etag == "" {
		t.Fatalf("desired-state status=%d etag=%q", ds1.StatusCode, etag)
	}
	ds304 := doJSON(t, http.MethodGet, ts.URL+"/agent/v1/desired-state", nil, map[string]string{
		"X-Node-Token": enrolOut.AgentToken, "If-None-Match": etag,
	}, nil)
	_ = ds304.Body.Close()
	if ds304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", ds304.StatusCode)
	}

	// Agent report with full ADR-0005 payload (containers, provisioning_results, relay_stats, audit)
	repResp := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/report", map[string]any{
		"reconciled_generation": 1,
		"health":                "ok",
		"containers":            []map[string]any{{"name": "awg", "status": "running"}},
		"provisioning_results":  []map[string]any{{"generation": 1, "ok": true}},
		"relay_stats":           []map[string]any{},
		"audit":                 map[string]any{"score": "optimal"},
	}, agentHdr, nil)
	_ = repResp.Body.Close()
	if repResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on full /agent/v1/report, got %d", repResp.StatusCode)
	}

	// Create L4 Relay + Amnis Router peer with S2S CIDR
	relResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/relays", map[string]any{
		"target_node_id": enrolOut.Node.ID, "protocol": "udp",
		"listen_host": "203.0.113.20", "listen_port": 44321, "target_port": 45921,
		"region": "RU", "label": "Moscow L4", "is_default": true,
	}, hdr, cookies)
	_ = relResp.Body.Close()
	if relResp.StatusCode != http.StatusCreated {
		t.Fatalf("create relay status=%d", relResp.StatusCode)
	}

	peerResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers", map[string]any{
		"node_id": enrolOut.Node.ID, "name": "Home Keenetic",
		"device_type": "router", "routed_cidrs": "192.168.1.0/24",
	}, hdr, cookies)
	var peerOut struct {
		Peer domain.Peer `json:"peer"`
	}
	_ = json.NewDecoder(peerResp.Body).Decode(&peerOut)
	_ = peerResp.Body.Close()
	if peerResp.StatusCode != http.StatusCreated || peerOut.Peer.DeviceType != domain.DeviceRouter {
		t.Fatalf("create router peer status=%d peer=%+v", peerResp.StatusCode, peerOut.Peer)
	}
	assertPeerNodeName(t, ts.URL, peerOut.Peer.ID, enrolOut.Node.Name, hdr, cookies)

	// Issue /sub/<token> and verify Amnis JSON v2 cascade payload + .conf MTU=1340
	shResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers/"+peerOut.Peer.ID+"/share", map[string]int{"ttl_hours": 24}, hdr, cookies)
	var shOut struct {
		SharePath string `json:"share_path"`
	}
	_ = json.NewDecoder(shResp.Body).Decode(&shOut)
	_ = shResp.Body.Close()
	if shResp.StatusCode != http.StatusCreated || !strings.HasPrefix(shOut.SharePath, "/sub/") {
		t.Fatalf("issue share status=%d path=%q", shResp.StatusCode, shOut.SharePath)
	}

	subJSON := doJSON(t, http.MethodGet, ts.URL+shOut.SharePath, nil, map[string]string{"Accept": "application/json"}, nil)
	var subPayload map[string]any
	_ = json.NewDecoder(subJSON.Body).Decode(&subPayload)
	_ = subJSON.Body.Close()
	if subJSON.StatusCode != http.StatusOK || subPayload["cascade_mode"] != "cascade" || subPayload["revision"] == "" {
		t.Fatalf("sub JSON v2 mismatch: status=%d payload=%+v", subJSON.StatusCode, subPayload)
	}

	subConf := doJSON(t, http.MethodGet, ts.URL+shOut.SharePath+"/conf", nil, nil, nil)
	var confBuf bytes.Buffer
	_, _ = confBuf.ReadFrom(subConf.Body)
	_ = subConf.Body.Close()
	if !strings.Contains(confBuf.String(), "MTU = 1340") || !strings.Contains(confBuf.String(), "Endpoint = 203.0.113.20:44321") {
		t.Fatalf("router .conf mismatch:\n%s", confBuf.String())
	}

	// Revoke share link -> 404
	revResp := doJSON(t, http.MethodDelete, ts.URL+"/api/v1/peers/"+peerOut.Peer.ID+"/share", nil, hdr, cookies)
	_ = revResp.Body.Close()
	subGone := doJSON(t, http.MethodGet, ts.URL+shOut.SharePath, nil, nil, nil)
	_ = subGone.Body.Close()
	if subGone.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after revoke, got %d", subGone.StatusCode)
	}

	// 5. Settings secret masking + backup + AgentHandler scoping
	putSet := doJSON(t, http.MethodPut, ts.URL+"/api/v1/settings", map[string]string{
		"telegram_bot_token": "123456789:test-secret-bot-token",
	}, hdr, cookies)
	_ = putSet.Body.Close()
	getSet := doJSON(t, http.MethodGet, ts.URL+"/api/v1/settings", nil, hdr, cookies)
	var setOut struct {
		Settings map[string]string `json:"settings"`
	}
	_ = json.NewDecoder(getSet.Body).Decode(&setOut)
	_ = getSet.Body.Close()
	if setOut.Settings["telegram_bot_token"] != "********" {
		t.Fatalf("expected masked bot token, got %q", setOut.Settings["telegram_bot_token"])
	}

	bkpResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/maintenance/backup", nil, hdr, cookies)
	_ = bkpResp.Body.Close()
	if bkpResp.StatusCode != http.StatusOK {
		t.Fatalf("backup status=%d", bkpResp.StatusCode)
	}

	// AgentHandler strictly serves /agent/v1/* and rejects /api/v1/*
	agentTS := httptest.NewServer(srv.AgentHandler())
	t.Cleanup(agentTS.Close)
	blocked := doJSON(t, http.MethodGet, agentTS.URL+"/api/v1/nodes", nil, hdr, cookies)
	_ = blocked.Body.Close()
	if blocked.StatusCode != http.StatusNotFound {
		t.Fatalf("AgentHandler must block /api/v1/*, got %d", blocked.StatusCode)
	}
}

func TestV1AgentWireCompatibilityAndMonotonicTraffic(t *testing.T) {
	t.Parallel()
	_, db, ts := newTestServer(t)
	ctx := context.Background()

	// Seed a migrated node + peer + relay rule matching v1 nezia-agent v0.10.0 state.
	rawTok := "v1-agent-enrolment-token-32bytes"
	relayNode := &domain.Node{
		Name:               "entry-1",
		Role:               domain.NodeRoleEntry,
		Status:             domain.NodeStatusActive,
		Engine:             domain.EngineKernel,
		Endpoint:           "198.51.100.11:5559",
		AgentTokenHash:     auth.HashToken(rawTok),
		DesiredGeneration:  7,
		ReportedGeneration: 7,
		AWGServerConfig:    json.RawMessage(`{"container":"host","tool":"awg","config_path":"/etc/amnezia/amneziawg/awg-clients.conf"}`),
	}
	if err := db.CreateNode(ctx, relayNode); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	owner := &domain.User{Username: "alice", FirstName: "Alice"}
	if err := db.CreateUser(ctx, owner); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	peer := &domain.Peer{
		UserID:            owner.ID,
		NodeID:            relayNode.ID,
		InterfaceName:     "awg-clients",
		Protocol:          domain.ProtocolAWG,
		ClientID:          "peer-pub-v1",
		Name:              "Alice Phone",
		Status:            domain.PeerStatusProvisioning,
		PublicKey:         "peer-pub-v1",
		AllowedIPs:        "10.8.1.2/32",
		PendingGeneration: 7,
		TrafficRx:         1000,
		TrafficTx:         2000,
		LastRxCount:       500,
		LastTxCount:       800,
	}
	if err := db.CreatePeer(ctx, peer); err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	fwd := &domain.RelayForward{
		RelayNodeID:  &relayNode.ID,
		TargetNodeID: relayNode.ID,
		Protocol:     domain.RelayProtoUDP,
		ListenHost:   "198.51.100.11",
		ListenPort:   44321,
		TargetPort:   5559,
		Label:        "Entry Relay",
		Enabled:      true,
		RxBytes:      5000,
		TxBytes:      6000,
		LastRxBytes:  5000,
		LastTxBytes:  6000,
	}
	if err := db.CreateRelay(ctx, fwd); err != nil {
		t.Fatalf("CreateRelay: %v", err)
	}

	hdr := map[string]string{"X-Node-Token": rawTok}

	// Register with extra v1/future field must succeed and return node name.
	reg := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/register", map[string]any{
		"agent_version":   "0.10.0",
		"schema_versions": []string{"1.0"},
		"capabilities":    []string{"awg", "relay-v1"},
		"future_field":    "ignored",
	}, hdr, nil)
	var regOut struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(reg.Body).Decode(&regOut)
	_ = reg.Body.Close()
	if reg.StatusCode != http.StatusOK || regOut.NodeID != "entry-1" {
		t.Fatalf("v1 register status=%d node_id=%q", reg.StatusCode, regOut.NodeID)
	}

	// DesiredState must expose schema_version "1.0", container "host", and bare ETag "7".
	dsResp := doJSON(t, http.MethodGet, ts.URL+"/agent/v1/desired-state", nil, hdr, nil)
	var ds struct {
		SchemaVersion string `json:"schema_version"`
		NodeID        string `json:"node_id"`
		Containers    []struct {
			Name string `json:"name"`
		} `json:"containers"`
	}
	_ = json.NewDecoder(dsResp.Body).Decode(&ds)
	etag := dsResp.Header.Get("ETag")
	_ = dsResp.Body.Close()
	if dsResp.StatusCode != http.StatusOK || ds.SchemaVersion != "1.0" || !strings.HasPrefix(etag, "7-") || len(ds.Containers) != 1 || ds.Containers[0].Name != "host" {
		t.Fatalf("unexpected v1 desired-state: status=%d etag=%q ds=%+v", dsResp.StatusCode, etag, ds)
	}
	// Quoted or bare If-None-Match matching the server ETag both yield 304.
	ds304 := doJSON(t, http.MethodGet, ts.URL+"/agent/v1/desired-state", nil, map[string]string{
		"X-Node-Token": rawTok, "If-None-Match": `"` + etag + `"`,
	}, nil)
	_ = ds304.Body.Close()
	if ds304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 for quoted bare generation, got %d", ds304.StatusCode)
	}

	// Report #1: counters advance (500->700 => +200 rx, 800->1100 => +300 tx) and activate provisioning peer.
	rep1 := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/report", map[string]any{
		"reconciled_generation": 7,
		"health":                "healthy",
		"traffic":               []map[string]any{{"client_id": "peer-pub-v1", "rx": 700, "tx": 1100, "last_handshake": 1760000000}},
		"relay_stats": []map[string]any{
			{"relay_id": 1, "bytes_in": 5400, "bytes_out": 6500, "packets_in": 10, "packets_out": 12},
			{"relay_id": 99, "bytes_in": 99999, "bytes_out": 99999, "packets_in": 1, "packets_out": 1},
		},
	}, hdr, nil)
	_ = rep1.Body.Close()
	if rep1.StatusCode != http.StatusOK {
		t.Fatalf("report 1 status=%d", rep1.StatusCode)
	}

	// Report #2: interface rebooted -> counters reset to 50/60 (must ADD 50/60, NOT overwrite).
	rep2 := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/report", map[string]any{
		"reconciled_generation": 7,
		"health":                "healthy",
		"traffic":               []map[string]any{{"client_id": "peer-pub-v1", "rx": 50, "tx": 60}},
		"relay_stats":           []map[string]any{{"relay_id": 1, "bytes_in": 100, "bytes_out": 200, "packets_in": 2, "packets_out": 3}},
	}, hdr, nil)
	_ = rep2.Body.Close()
	if rep2.StatusCode != http.StatusOK {
		t.Fatalf("report 2 status=%d", rep2.StatusCode)
	}

	gotPeer, err := db.GetPeerByID(ctx, peer.ID)
	if err != nil {
		t.Fatalf("GetPeerByID: %v", err)
	}
	if gotPeer.Status != domain.PeerStatusActive || gotPeer.TrafficRx != 1250 || gotPeer.TrafficTx != 2360 {
		t.Fatalf("peer monotonic traffic mismatch: status=%s rx=%d tx=%d", gotPeer.Status, gotPeer.TrafficRx, gotPeer.TrafficTx)
	}
	gotFwd, err := db.GetRelayByID(ctx, fwd.ID)
	if err != nil {
		t.Fatalf("GetRelayByID: %v", err)
	}
	if gotFwd.RxBytes != 5500 || gotFwd.TxBytes != 6700 || gotFwd.Packets != 5 {
		t.Fatalf("relay monotonic traffic mismatch: rx=%d tx=%d pkts=%d", gotFwd.RxBytes, gotFwd.TxBytes, gotFwd.Packets)
	}

	assertMonthlyTrafficAndSnapshot(t, db, owner.ID, peer.ID, relayNode.ID)
}

func assertMonthlyTrafficAndSnapshot(t *testing.T, db *sqlite.DB, ownerID, peerID, nodeID string) {
	t.Helper()
	ctx := context.Background()
	month := time.Now().UTC().Format("2006-01")
	peerMonthly, err := db.ListPeerMonthlyTraffic(ctx, month)
	if err != nil {
		t.Fatalf("ListPeerMonthlyTraffic: %v", err)
	}
	if got := peerMonthly[peerID]; got.RxBytes != 250 || got.TxBytes != 360 {
		t.Fatalf("peer monthly traffic mismatch: got=%+v want rx=250 tx=360", got)
	}
	userMonthly, err := db.ListUserMonthlyTraffic(ctx, month)
	if err != nil {
		t.Fatalf("ListUserMonthlyTraffic: %v", err)
	}
	if got := userMonthly[ownerID]; got.PeerCount != 1 || got.RxBytes != 250 || got.TxBytes != 360 {
		t.Fatalf("user monthly traffic mismatch: got=%+v", got)
	}
	snaps, err := db.ListTrafficSnapshots(ctx, nodeID, time.Now().UTC().Add(-time.Hour))
	if err != nil || len(snaps) != 1 {
		t.Fatalf("expected 1 throttled traffic snapshot for back-to-back reports, got %d err=%v", len(snaps), err)
	}
}

func assertPeerNodeName(t *testing.T, baseURL, peerID, wantNode string, hdr map[string]string, cookies []*http.Cookie) {
	t.Helper()
	listResp := doJSON(t, http.MethodGet, baseURL+"/api/v1/peers", nil, hdr, cookies)
	var listOut struct {
		Peers []domain.Peer `json:"peers"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listOut)
	_ = listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK || len(listOut.Peers) == 0 || listOut.Peers[0].NodeName != wantNode {
		t.Fatalf("GET /api/v1/peers must populate node_name=%q, got status=%d peers=%+v", wantNode, listResp.StatusCode, listOut.Peers)
	}
	getResp := doJSON(t, http.MethodGet, baseURL+"/api/v1/peers/"+peerID, nil, hdr, cookies)
	var getOut struct {
		Peer domain.Peer `json:"peer"`
	}
	_ = json.NewDecoder(getResp.Body).Decode(&getOut)
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK || getOut.Peer.NodeName != wantNode {
		t.Fatalf("GET /api/v1/peers/{id} must populate node_name=%q, got status=%d peer=%+v", wantNode, getResp.StatusCode, getOut.Peer)
	}
}
