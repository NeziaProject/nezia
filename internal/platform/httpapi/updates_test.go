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

func TestSystemUpdatesAndNodeProtocolAdaptation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	fakeGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"tag_name":     "v2.5.0",
			"html_url":     "https://github.com/NeziaProject/nezia/releases/tag/v2.5.0",
			"published_at": "2026-12-19T10:00:00Z",
			"body":         "Protocol 3.2 support and faster reconcile.",
		})
	}))
	t.Cleanup(fakeGH.Close)

	srv := New(&Config{}, db, nil, nil, nil)
	srv.updates.apiURL = fakeGH.URL
	srv.updates.client = fakeGH.Client()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Bootstrap admin + session
	rawSetup := "setup-tok-updates-test"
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
		Name:            "edge-1",
		Role:            domain.NodeRoleStandalone,
		Engine:          domain.EngineKernel,
		AgentVersion:    "v0.10.0",
		AgentTokenHash:  auth.HashToken("edge-tok-1"),
		AWGClientParams: json.RawMessage(`{"endpoint_host":"198.51.100.1","listen_port":5559,"server_public_key":"pub","HeaderProtectionKey":"hpk"}`),
		LastAudit:       json.RawMessage(`{"system":{"awg_kmod_loaded":true,"awg_kmod_version":"3.1.1"}}`),
	}
	if err = db.CreateNode(ctx, node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	hdr := map[string]string{"X-CSRF-Token": setupBody.CSRFToken}
	updRes := doJSON(t, http.MethodGet, ts.URL+"/api/v1/system/updates", nil, hdr, cookies)
	defer func() { _ = updRes.Body.Close() }()
	if updRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /system/updates status=%d", updRes.StatusCode)
	}
	var upd struct {
		CheckStatus  string `json:"check_status"`
		HasAction    bool   `json:"has_action"`
		ControlPlane struct {
			LatestVersion   string `json:"latest_version"`
			UpdateAvailable bool   `json:"update_available"`
		} `json:"control_plane"`
		Nodes []struct {
			NodeID         string `json:"node_id"`
			AgentOutdated  bool   `json:"agent_outdated"`
			ProtocolStatus string `json:"protocol_status"`
		} `json:"nodes"`
	}
	if err = json.NewDecoder(updRes.Body).Decode(&upd); err != nil {
		t.Fatalf("decode updates: %v", err)
	}
	if upd.CheckStatus != "ok" || !upd.HasAction || upd.ControlPlane.LatestVersion != "v2.5.0" || !upd.ControlPlane.UpdateAvailable {
		t.Fatalf("unexpected control plane updates: %+v", upd)
	}
	if len(upd.Nodes) != 1 || !upd.Nodes[0].AgentOutdated || upd.Nodes[0].ProtocolStatus != "current" {
		t.Fatalf("unexpected node update row: %+v", upd.Nodes)
	}

	// Patch extra protocol parameters for forward-compatible AWG 3.2+ evolution.
	patchRes := doJSON(t, http.MethodPatch, ts.URL+"/api/v1/nodes/"+node.ID+"/protocol", map[string]any{
		"mtu":          1360,
		"extra_params": map[string]string{"MagicPaddingV4": "64-128"},
	}, hdr, cookies)
	_ = patchRes.Body.Close()
	if patchRes.StatusCode != http.StatusOK {
		t.Fatalf("PATCH protocol status=%d", patchRes.StatusCode)
	}

	// Reject reserved key override.
	badRes := doJSON(t, http.MethodPatch, ts.URL+"/api/v1/nodes/"+node.ID+"/protocol", map[string]any{
		"extra_params": map[string]string{"PrivateKey": "hijack"},
	}, hdr, cookies)
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on reserved key override, got %d", badRes.StatusCode)
	}

	// Verify client-apps priority (DefaultVPN #1 > AmneziaVPN #2 > AmneziaWG #3).
	appsRes := doJSON(t, http.MethodGet, ts.URL+"/api/v1/client-apps", nil, hdr, cookies)
	defer func() { _ = appsRes.Body.Close() }()
	var appsBody struct {
		Apps []struct {
			ID       string `json:"id"`
			Priority int    `json:"priority"`
		} `json:"apps"`
	}
	if err = json.NewDecoder(appsRes.Body).Decode(&appsBody); err != nil || len(appsBody.Apps) < 3 {
		t.Fatalf("decode client-apps: %+v err=%v", appsBody, err)
	}
	if appsBody.Apps[0].ID != "defaultvpn" || appsBody.Apps[1].ID != "amneziavpn" || appsBody.Apps[2].ID != "amneziawg" {
		t.Fatalf("unexpected client app priority: %+v", appsBody.Apps)
	}

	// Provision peer, update node protocol ExtraParams -> peer becomes stale -> migrate via rerender -> transfer to Telegram user.
	createPeer := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers", map[string]any{
		"node_id": node.ID, "name": "Test iPhone", "device_type": "standard",
	}, hdr, cookies)
	var peerDetail struct {
		Peer struct {
			ID string `json:"id"`
		} `json:"peer"`
	}
	_ = json.NewDecoder(createPeer.Body).Decode(&peerDetail)
	_ = createPeer.Body.Close()
	if peerDetail.Peer.ID == "" {
		t.Fatal("failed to create peer for migration test")
	}

	// Change ExtraParams -> peer becomes stale
	p2 := doJSON(t, http.MethodPatch, ts.URL+"/api/v1/nodes/"+node.ID+"/protocol", map[string]any{
		"extra_params": map[string]string{"MagicPaddingV4": "128-256"},
	}, hdr, cookies)
	_ = p2.Body.Close()

	migRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+node.ID+"/migrate-configs", map[string]string{
		"mode": "rerender",
	}, hdr, cookies)
	var migBody struct {
		Migrated int `json:"migrated"`
	}
	_ = json.NewDecoder(migRes.Body).Decode(&migBody)
	_ = migRes.Body.Close()
	if migRes.StatusCode != http.StatusOK || migBody.Migrated != 1 {
		t.Fatalf("expected 1 migrated peer, status=%d body=%+v", migRes.StatusCode, migBody)
	}

	// Transfer peer to numeric Telegram ID (auto-creates user & revokes /sub links)
	tgTarget := int64(777888999)
	xferRes := doJSON(t, http.MethodPost, ts.URL+"/api/v1/peers/"+peerDetail.Peer.ID+"/transfer", map[string]any{
		"telegram_id":     tgTarget,
		"notify_telegram": false,
	}, hdr, cookies)
	var xferBody struct {
		User struct {
			TelegramID int64 `json:"telegram_id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(xferRes.Body).Decode(&xferBody)
	_ = xferRes.Body.Close()
	if xferRes.StatusCode != http.StatusOK || xferBody.User.TelegramID != tgTarget {
		t.Fatalf("transfer failed: status=%d body=%+v", xferRes.StatusCode, xferBody)
	}

	assertAgentUpgradeOTARoundtrip(t, ts.URL, node.ID, srv.fleet.CPInstanceID, hdr, cookies)
}

func assertAgentUpgradeOTARoundtrip(t *testing.T, baseURL, nodeID, cpInstanceID string, hdr map[string]string, cookies []*http.Cookie) {
	t.Helper()
	upgRes := doJSON(t, http.MethodPost, baseURL+"/api/v1/nodes/"+nodeID+"/upgrade-agent", map[string]string{
		"version": "v2.5.0",
	}, hdr, cookies)
	var upgBody struct {
		TargetVersion string `json:"target_version"`
	}
	_ = json.NewDecoder(upgRes.Body).Decode(&upgBody)
	_ = upgRes.Body.Close()
	if upgRes.StatusCode != http.StatusOK || upgBody.TargetVersion != "v2.5.0" {
		t.Fatalf("upgrade-agent failed: status=%d body=%+v", upgRes.StatusCode, upgBody)
	}

	dsRes := doJSON(t, http.MethodGet, baseURL+"/agent/v1/desired-state", nil, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	var dsBody struct {
		TargetAgentVersion string `json:"target_agent_version"`
	}
	_ = json.NewDecoder(dsRes.Body).Decode(&dsBody)
	_ = dsRes.Body.Close()
	if dsRes.StatusCode != http.StatusOK || dsBody.TargetAgentVersion != "v2.5.0" {
		t.Fatalf("expected target_agent_version=v2.5.0 in desired-state, status=%d body=%+v", dsRes.StatusCode, dsBody)
	}

	regRes := doJSON(t, http.MethodPost, baseURL+"/agent/v1/register", map[string]any{
		"agent_version": "2.5.0",
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = regRes.Body.Close()
	if regRes.StatusCode != http.StatusOK {
		t.Fatalf("register after upgrade status=%d", regRes.StatusCode)
	}

	dsRes2 := doJSON(t, http.MethodGet, baseURL+"/agent/v1/desired-state", nil, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	var dsBody2 struct {
		TargetAgentVersion string `json:"target_agent_version"`
	}
	_ = json.NewDecoder(dsRes2.Body).Decode(&dsBody2)
	_ = dsRes2.Body.Close()
	if dsBody2.TargetAgentVersion != "" {
		t.Fatalf("expected target_agent_version cleared after agent registered 2.5.0, got %q", dsBody2.TargetAgentVersion)
	}

	// Queue pull-only AWG 3.1+ setup -> desired-state emits setup_awg -> report clears it.
	setupRes := doJSON(t, http.MethodPost, baseURL+"/api/v1/nodes/"+nodeID+"/setup-awg", map[string]any{
		"interface_name": "awg0",
		"listen_port":    44820,
		"subnet_prefix":  "10.9.31",
	}, hdr, cookies)
	var setupBody struct {
		RequestID         string `json:"request_id"`
		DesiredGeneration int64  `json:"desired_generation"`
	}
	_ = json.NewDecoder(setupRes.Body).Decode(&setupBody)
	_ = setupRes.Body.Close()
	if setupRes.StatusCode != http.StatusOK || setupBody.RequestID == "" {
		t.Fatalf("setup-awg failed: status=%d body=%+v", setupRes.StatusCode, setupBody)
	}

	dsRes3 := doJSON(t, http.MethodGet, baseURL+"/agent/v1/desired-state", nil, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	var dsBody3 struct {
		SetupAWG *struct {
			RequestID     string `json:"request_id"`
			InterfaceName string `json:"interface_name"`
			ListenPort    int    `json:"listen_port"`
			Script        string `json:"script"`
		} `json:"setup_awg"`
	}
	_ = json.NewDecoder(dsRes3.Body).Decode(&dsBody3)
	_ = dsRes3.Body.Close()
	if dsRes3.StatusCode != http.StatusOK || dsBody3.SetupAWG == nil || dsBody3.SetupAWG.RequestID != setupBody.RequestID || dsBody3.SetupAWG.InterfaceName == "" || dsBody3.SetupAWG.Script != "" {
		t.Fatalf("expected declarative setup_awg without raw script in desired-state (C-01), status=%d body=%+v", dsRes3.StatusCode, dsBody3)
	}

	repRes := doJSON(t, http.MethodPost, baseURL+"/agent/v1/report", map[string]any{
		"reconciled_generation": setupBody.DesiredGeneration,
		"health":                "healthy",
		"provisioning_results": []map[string]any{
			{"generation": setupBody.DesiredGeneration, "ok": true, "detail": "awg-setup:ready awg0 :44820/udp (AWG 3.1+ Mode A)"},
		},
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = repRes.Body.Close()

	dsRes4 := doJSON(t, http.MethodGet, baseURL+"/agent/v1/desired-state", nil, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	var dsBody4 struct {
		SetupAWG *struct{ RequestID string } `json:"setup_awg"`
	}
	_ = json.NewDecoder(dsRes4.Body).Decode(&dsBody4)
	_ = dsRes4.Body.Close()
	if dsBody4.SetupAWG != nil {
		t.Fatalf("expected setup_awg cleared after reconciled report, got %+v", dsBody4.SetupAWG)
	}

	// Failed agent self-update must clear pending flag and surface agent_upgrade_error (never hang UI).
	uFail := doJSON(t, http.MethodPost, baseURL+"/api/v1/nodes/"+nodeID+"/upgrade-agent", map[string]string{
		"version": "v2.6.0",
	}, hdr, cookies)
	_ = uFail.Body.Close()

	errRep := doJSON(t, http.MethodPost, baseURL+"/agent/v1/report", map[string]any{
		"reconciled_generation": setupBody.DesiredGeneration + 1,
		"health":                "error",
		"provisioning_results": []map[string]any{
			{"generation": setupBody.DesiredGeneration + 1, "ok": false, "detail": "agent self-update: open /usr/bin/.nezia-agent-ota: read-only file system"},
		},
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = errRep.Body.Close()

	updCheck := doJSON(t, http.MethodGet, baseURL+"/api/v1/system/updates", nil, hdr, cookies)
	var updCheckBody struct {
		Nodes []struct {
			NodeID              string `json:"node_id"`
			AgentUpgradePending string `json:"agent_upgrade_pending"`
			AgentUpgradeError   string `json:"agent_upgrade_error"`
		} `json:"nodes"`
	}
	_ = json.NewDecoder(updCheck.Body).Decode(&updCheckBody)
	_ = updCheck.Body.Close()
	if len(updCheckBody.Nodes) != 1 || updCheckBody.Nodes[0].AgentUpgradePending != "" || !strings.Contains(updCheckBody.Nodes[0].AgentUpgradeError, "read-only file system") {
		t.Fatalf("expected failed OTA cleared and error surfaced, got %+v", updCheckBody.Nodes)
	}

	// Subsequent manual upgrade (registering newer version without pending flag) must clear stale agent_upgrade_error.
	regManual := doJSON(t, http.MethodPost, baseURL+"/agent/v1/register", map[string]any{
		"agent_version": "2.6.0",
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = regManual.Body.Close()
	if regManual.StatusCode != http.StatusOK {
		t.Fatalf("manual register status=%d", regManual.StatusCode)
	}
	updCleared := doJSON(t, http.MethodGet, baseURL+"/api/v1/system/updates", nil, hdr, cookies)
	var updClearedBody struct {
		Nodes []struct {
			AgentUpgradeError string `json:"agent_upgrade_error"`
		} `json:"nodes"`
	}
	_ = json.NewDecoder(updCleared.Body).Decode(&updClearedBody)
	_ = updCleared.Body.Close()
	if len(updClearedBody.Nodes) != 1 || updClearedBody.Nodes[0].AgentUpgradeError != "" {
		t.Fatalf("expected stale agent_upgrade_error cleared after newer agent registered, got %+v", updClearedBody.Nodes)
	}

	assertCPUpgradeOTARoundtrip(t, baseURL, nodeID, cpInstanceID, setupBody.DesiredGeneration+2, hdr, cookies)
}

func assertCPUpgradeOTARoundtrip(t *testing.T, baseURL, nodeID, cpInstanceID string, failGen int64, hdr map[string]string, cookies []*http.Cookie) {
	t.Helper()
	// Control Plane 1-click OTA: requires a registered local agent with `cp-ota` capability.
	noCapRes := doJSON(t, http.MethodPost, baseURL+"/api/v1/system/updates/upgrade-control-plane", map[string]string{
		"version": "v2.5.0",
	}, hdr, cookies)
	_ = noCapRes.Body.Close()
	if noCapRes.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 before cp-ota agent registers, got %d", noCapRes.StatusCode)
	}

	// Remote node advertising cp-ota with wrong or empty cp_instance_id MUST be rejected!
	regSpoof := doJSON(t, http.MethodPost, baseURL+"/agent/v1/register", map[string]any{
		"agent_version":  "2.5.0",
		"capabilities":   []string{"awg-3.1", "ota-self-update", "cp-ota"},
		"cp_instance_id": "wrong-remote-host-token",
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = regSpoof.Body.Close()

	spoofRes := doJSON(t, http.MethodPost, baseURL+"/api/v1/system/updates/upgrade-control-plane", map[string]string{
		"version": "v2.5.0",
	}, hdr, cookies)
	_ = spoofRes.Body.Close()
	if spoofRes.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 when remote agent sent mismatched cp_instance_id, got %d", spoofRes.StatusCode)
	}

	regCP := doJSON(t, http.MethodPost, baseURL+"/agent/v1/register", map[string]any{
		"agent_version":  "2.5.0",
		"capabilities":   []string{"awg-3.1", "ota-self-update", "cp-ota"},
		"cp_instance_id": cpInstanceID,
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = regCP.Body.Close()
	if regCP.StatusCode != http.StatusOK {
		t.Fatalf("register cp-ota status=%d", regCP.StatusCode)
	}

	cpUpg := doJSON(t, http.MethodPost, baseURL+"/api/v1/system/updates/upgrade-control-plane", map[string]string{
		"version": "v2.5.0",
	}, hdr, cookies)
	var cpUpgBody struct {
		TargetVersion string `json:"target_version"`
		NodeID        string `json:"node_id"`
	}
	_ = json.NewDecoder(cpUpg.Body).Decode(&cpUpgBody)
	_ = cpUpg.Body.Close()
	if cpUpg.StatusCode != http.StatusOK || cpUpgBody.TargetVersion != "v2.5.0" || cpUpgBody.NodeID != nodeID {
		t.Fatalf("upgrade-control-plane failed: status=%d body=%+v", cpUpg.StatusCode, cpUpgBody)
	}

	dsCP := doJSON(t, http.MethodGet, baseURL+"/agent/v1/desired-state", nil, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	var dsCPBody struct {
		TargetControlPlaneVersion string `json:"target_cp_version"`
	}
	_ = json.NewDecoder(dsCP.Body).Decode(&dsCPBody)
	_ = dsCP.Body.Close()
	if dsCP.StatusCode != http.StatusOK || dsCPBody.TargetControlPlaneVersion != "v2.5.0" {
		t.Fatalf("expected target_cp_version=v2.5.0 in desired-state, status=%d body=%+v", dsCP.StatusCode, dsCPBody)
	}

	// Failed CP OTA report must clear pending flag and surface upgrade_error.
	cpFailRep := doJSON(t, http.MethodPost, baseURL+"/agent/v1/report", map[string]any{
		"reconciled_generation": failGen,
		"health":                "error",
		"cp_instance_id":        cpInstanceID,
		"provisioning_results": []map[string]any{
			{"generation": failGen, "ok": false, "detail": "cp self-update: sha256 mismatch"},
		},
	}, map[string]string{"X-Node-Token": "edge-tok-1"}, nil)
	_ = cpFailRep.Body.Close()

	updCP := doJSON(t, http.MethodGet, baseURL+"/api/v1/system/updates", nil, hdr, cookies)
	var updCPBody struct {
		ControlPlane struct {
			CanOTA         bool   `json:"can_ota"`
			UpgradePending string `json:"upgrade_pending"`
			UpgradeError   string `json:"upgrade_error"`
		} `json:"control_plane"`
	}
	_ = json.NewDecoder(updCP.Body).Decode(&updCPBody)
	_ = updCP.Body.Close()
	if !updCPBody.ControlPlane.CanOTA || updCPBody.ControlPlane.UpgradePending != "" || !strings.Contains(updCPBody.ControlPlane.UpgradeError, "sha256 mismatch") {
		t.Fatalf("unexpected control_plane OTA state after error: %+v", updCPBody.ControlPlane)
	}
}

func TestSanitizeReleaseNotesStripsCommitHashesAndMergeLines(t *testing.T) {
	t.Parallel()
	raw := "## Changelog\n* 4a4aedb fix(ota): auto-clear stale errors\n* 81e93b4 Merge pull request #9 from dependabot\n### Fixed\n- **Cleaner UI**: strips commit hashes"
	got := sanitizeReleaseNotes(raw)
	if strings.Contains(got, "4a4aedb") || strings.Contains(got, "Merge pull request") || strings.Contains(got, "## Changelog") {
		t.Fatalf("unexpected raw git noise in sanitized release notes: %q", got)
	}
	if !strings.Contains(got, "• fix(ota): auto-clear stale errors") || !strings.Contains(got, "• Cleaner UI: strips commit hashes") {
		t.Fatalf("expected clean bullet points, got: %q", got)
	}
}
