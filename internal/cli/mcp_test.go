// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPServerInitializeListAndReadOnlyGuard(t *testing.T) {
	t.Parallel()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/fleet/doctor" {
			_, _ = w.Write([]byte(`{"status":"pass","summary":{"pass":6,"warn":0,"fail":0}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer apiSrv.Close()

	cli, err := NewAPIClient(&ClientContext{URL: apiSrv.URL, Token: "tok-123"})
	if err != nil {
		t.Fatal(err)
	}
	mcp := &MCPServer{API: cli, AllowWrite: false}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"nezia_fleet_doctor","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nezia_fleet_link","arguments":{"from_node":"a","to_node":"b","role":"backup-exit"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := mcp.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}

	var resp2, resp3, resp4 map[string]any
	_ = json.Unmarshal([]byte(lines[1]), &resp2)
	_ = json.Unmarshal([]byte(lines[2]), &resp3)
	_ = json.Unmarshal([]byte(lines[3]), &resp4)

	tools := resp2["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 5 {
		t.Fatalf("expected 5 read-only MCP tools when AllowWrite=false, got %d", len(tools))
	}
	if resp3["result"].(map[string]any)["isError"] != false {
		t.Fatalf("expected nezia_fleet_doctor to succeed, got %v", resp3)
	}
	if resp4["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected write tool nezia_fleet_link to be blocked in read-only mode, got %v", resp4)
	}
}
