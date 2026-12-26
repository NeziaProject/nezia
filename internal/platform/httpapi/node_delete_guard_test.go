// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/httpapi"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestDeletePrimaryControlPlaneNodeBlocked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "nezia.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key, _ := auth.GenerateMasterKey()
	sealer, _ := auth.NewSealer(key)

	cpNode := &domain.Node{
		Name: "nl-cp-primary", Role: domain.NodeRoleStandalone, Status: domain.NodeStatusActive,
		Endpoint: "198.51.100.10:51820", AgentTokenHash: auth.HashToken("tok-cp"),
	}
	secNode := &domain.Node{
		Name: "nl-exit-2", Role: domain.NodeRoleExit, Status: domain.NodeStatusActive,
		Endpoint: "198.51.100.20:51820", AgentTokenHash: auth.HashToken("tok-sec"),
	}
	if err := db.CreateNode(ctx, cpNode); err != nil {
		t.Fatalf("create cp node: %v", err)
	}
	if err := db.CreateNode(ctx, secNode); err != nil {
		t.Fatalf("create secondary node: %v", err)
	}
	if err := db.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   fleet.SettingCPOTANodeID,
		Value: cpNode.ID,
	}); err != nil {
		t.Fatalf("set cp_ota_node_id: %v", err)
	}

	const svcTok = "test-service-token-node-delete-guard"
	srv := httpapi.New(&httpapi.Config{BackupDir: t.TempDir(), ServiceToken: svcTok}, db, sealer, plugins.NewBus(), nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	doReq := func(method, path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, http.NoBody)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("X-Service-Token", svcTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do req: %v", err)
		}
		return resp
	}

	// 1. GET /api/v1/nodes marks only cpNode as is_control_plane=true.
	listResp := doReq(http.MethodGet, "/api/v1/nodes")
	defer func() { _ = listResp.Body.Close() }()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/nodes = %d, want 200", listResp.StatusCode)
	}
	var payload struct {
		Nodes []struct {
			ID             string `json:"id"`
			IsControlPlane bool   `json:"is_control_plane"`
		} `json:"nodes"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode nodes: %v", err)
	}
	seenCP, seenSec := false, false
	for _, n := range payload.Nodes {
		if n.ID == cpNode.ID {
			seenCP = true
			if !n.IsControlPlane {
				t.Fatal("expected primary Control Plane node to have is_control_plane=true")
			}
		}
		if n.ID == secNode.ID {
			seenSec = true
			if n.IsControlPlane {
				t.Fatal("expected secondary node to have is_control_plane=false")
			}
		}
	}
	if !seenCP || !seenSec {
		t.Fatalf("missing nodes in response: seenCP=%v seenSec=%v", seenCP, seenSec)
	}

	// 2. DELETE primary Control Plane node MUST return 409 Conflict and preserve it.
	delCP := doReq(http.MethodDelete, "/api/v1/nodes/"+cpNode.ID)
	_ = delCP.Body.Close()
	if delCP.StatusCode != http.StatusConflict {
		t.Fatalf("DELETE primary CP node = %d, want 409 Conflict", delCP.StatusCode)
	}
	if _, err := db.GetNodeByID(ctx, cpNode.ID); err != nil {
		t.Fatalf("primary CP node was deleted despite guard: %v", err)
	}

	// 3. DELETE secondary node MUST succeed with 200 OK.
	delSec := doReq(http.MethodDelete, "/api/v1/nodes/"+secNode.ID)
	_ = delSec.Body.Close()
	if delSec.StatusCode != http.StatusOK {
		t.Fatalf("DELETE secondary node = %d, want 200 OK", delSec.StatusCode)
	}
	if _, err := db.GetNodeByID(ctx, secNode.ID); err == nil {
		t.Fatal("expected secondary node to be deleted")
	}
}
