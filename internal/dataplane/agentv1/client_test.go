// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package agentv1

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestClientRegisterPollETagAndReport(t *testing.T) {
	t.Parallel()

	const wantTok = "node-token-test"
	mux := http.NewServeMux()
	mux.HandleFunc("/agent/v1/register", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Node-Token") != wantTok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(RegisterResponse{NodeID: "node-1", PollIntervalSeconds: 20})
	})
	mux.HandleFunc("/agent/v1/desired-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"gen-5"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"gen-5"`)
		_ = json.NewEncoder(w).Encode(DesiredState{SchemaVersion: "1", NodeID: "node-1", Generation: 5, State: StateActive})
	})
	mux.HandleFunc("/agent/v1/report", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cli, err := NewClient(&ClientConfig{Endpoint: srv.URL, NodeToken: wantTok})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()

	reg, err := cli.Register(ctx, &RegisterRequest{AgentVersion: "v2.0.0"})
	if err != nil || reg.NodeID != "node-1" || reg.PollInterval().Seconds() != 20 {
		t.Fatalf("Register: %+v err=%v", reg, err)
	}

	st, etag, err := cli.FetchDesiredState(ctx, "")
	if err != nil || st.Generation != 5 || etag != `"gen-5"` {
		t.Fatalf("FetchDesiredState: %+v etag=%q err=%v", st, etag, err)
	}
	if _, _, err = cli.FetchDesiredState(ctx, etag); !errors.Is(err, ErrNotModified) {
		t.Fatalf("expected ErrNotModified, got %v", err)
	}
	if err = cli.PostReport(ctx, &Report{ReconciledGeneration: 5, Health: HealthHealthy}); err != nil {
		t.Fatalf("PostReport: %v", err)
	}
}

func TestClientUnixSocketPrivilegeSeparation(t *testing.T) {
	t.Parallel()

	sock := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/agent/v1/register", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(RegisterResponse{NodeID: "local-1", PollIntervalSeconds: 10})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	cli, err := NewClient(&ClientConfig{Endpoint: "unix://" + sock, NodeToken: "local-tok"})
	if err != nil {
		t.Fatalf("NewClient unix: %v", err)
	}
	reg, err := cli.Register(context.Background(), &RegisterRequest{AgentVersion: "v2.0.0"})
	if err != nil || reg.NodeID != "local-1" {
		t.Fatalf("Register over unix socket: %+v err=%v", reg, err)
	}
}
