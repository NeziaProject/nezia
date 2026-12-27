// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestPromoteControlPlanePreservesCAAndRotatesLeaf(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dataDir := t.TempDir()
	pkiDir := filepath.Join(dataDir, "pki")
	if err := os.MkdirAll(pkiDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"ca.crt":               "CA-CERT",
		"ca.key":               "CA-KEY",
		"nezia-fleet-mtls.crt": "OLD-LEAF-CERT",
		"nezia-fleet-mtls.key": "OLD-LEAF-KEY",
	} {
		if err := os.WriteFile(filepath.Join(pkiDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.SettingCPOTANodeID, Value: "old-cp-node-id"})
	_ = db.Close()

	res, err := PromoteControlPlane(ctx, dataDir, ":8443")
	if err != nil {
		t.Fatalf("PromoteControlPlane: %v", err)
	}
	if !res.ClearedCPOTANodeID || !res.PreservedRootCA || !res.RotatedMTLSLeaf || res.MTLSAddr != ":8443" {
		t.Fatalf("unexpected PromoteResult: %+v", res)
	}

	// Verify Root CA untouched, leaf archived to .bak.
	if _, statErr := os.Stat(filepath.Join(pkiDir, "ca.crt")); statErr != nil {
		t.Fatalf("ca.crt missing: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(pkiDir, "nezia-fleet-mtls.crt")); !os.IsNotExist(statErr) {
		t.Fatalf("expected old leaf cert to be moved aside")
	}
	if _, statErr := os.Stat(filepath.Join(pkiDir, "nezia-fleet-mtls.crt.bak")); statErr != nil {
		t.Fatalf("expected leaf backup file: %v", statErr)
	}

	// Verify DB settings updated.
	db2, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	if st, _ := db2.GetSetting(ctx, fleet.SettingCPOTANodeID); st != nil && st.Value != "" {
		t.Fatalf("expected cleared cp_ota_node_id, got %q", st.Value)
	}
	if st, _ := db2.GetSetting(ctx, fleet.SettingFleetMTLSAddr); st == nil || st.Value != ":8443" {
		t.Fatalf("expected fleet_mtls_addr=:8443, got %+v", st)
	}
}

func TestPromoteControlPlaneEnrolsLocalAgent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	agentEnv := filepath.Join(tmp, "agent.env")
	if wErr := os.WriteFile(agentEnv, []byte("NEZIA_ENDPOINT=https://203.0.113.1:8443\nNEZIA_AGENT_TOKEN=old-tok\n"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}

	res, err := PromoteControlPlaneWithOptions(ctx, dataDir, &PromoteOptions{
		MTLSAddr:     ":8443",
		EnrolLocal:   true,
		AgentEnvPath: agentEnv,
		LocalName:    "new-cp-host",
	})
	if err != nil {
		t.Fatalf("PromoteControlPlaneWithOptions: %v", err)
	}
	if !res.EnrolledLocalAgent || res.LocalNodeName != "new-cp-host" {
		t.Fatalf("expected local agent enrolled, got %+v", res)
	}
	envRaw, err := os.ReadFile(agentEnv)
	if err != nil {
		t.Fatal(err)
	}
	vals, _ := readKeyValFile(agentEnv)
	if vals["NEZIA_ENDPOINT"] != "unix://"+defaultUnixSock || vals["NEZIA_AGENT_TOKEN"] == "" || vals["NEZIA_AGENT_TOKEN"] == "old-tok" {
		t.Fatalf("unexpected updated agent.env: %s", string(envRaw))
	}
	db2, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	n, err := db2.GetNodeByName(ctx, "new-cp-host")
	if err != nil || n.AgentTokenHash != auth.HashToken(vals["NEZIA_AGENT_TOKEN"]) {
		t.Fatalf("local node token hash mismatch: node=%+v err=%v", n, err)
	}
}

func TestServiceTokenLoopbackAndHelpFlags(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	serveEnv := filepath.Join(tmp, "serve.env")
	if err := os.WriteFile(serveEnv, []byte("NEZIA_LOOPBACK_ADDR=127.0.0.1:8000\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if tok, _, showErr := ManageServiceToken(serveEnv, "show"); showErr != nil || tok != "" {
		t.Fatalf("expected empty token on show, got %q err=%v", tok, showErr)
	}
	tok1, ch1, err := ManageServiceToken(serveEnv, "ensure")
	if err != nil || !ch1 || len(tok1) < 20 {
		t.Fatalf("ensure failed: tok=%q changed=%v err=%v", tok1, ch1, err)
	}
	tok2, ch2, err := ManageServiceToken(serveEnv, "ensure")
	if err != nil || ch2 || tok2 != tok1 {
		t.Fatalf("second ensure should be idempotent: tok=%q changed=%v err=%v", tok2, ch2, err)
	}
	tok3, ch3, err := ManageServiceToken(serveEnv, "rotate")
	if err != nil || !ch3 || tok3 == tok1 {
		t.Fatalf("rotate should generate new token: tok=%q changed=%v err=%v", tok3, ch3, err)
	}
	rawServe, _ := os.ReadFile(serveEnv)
	if !strings.Contains(string(rawServe), "NEZIA_LOOPBACK_ADDR=127.0.0.1:8000") || !strings.Contains(string(rawServe), "NEZIA_SERVICE_TOKEN="+tok3) {
		t.Fatalf("serve.env did not preserve existing keys: %s", string(rawServe))
	}
	if got := detectConfiguredLoopback(serveEnv); got != "127.0.0.1:8000" {
		t.Fatalf("detectConfiguredLoopback = %q, want 127.0.0.1:8000", got)
	}
	// P2-3: subcommand --help returns exit code 0.
	var outBuf, errBuf strings.Builder
	for _, fn := range []func([]string, *strings.Builder, *strings.Builder) int{
		func(a []string, o, e *strings.Builder) int { return RunUplinks(a, o, e) },
		func(a []string, o, e *strings.Builder) int { return RunSmartEntry(a, o, e) },
		func(a []string, o, e *strings.Builder) int { return RunBackup(a, o, e) },
		func(a []string, o, e *strings.Builder) int { return RunServiceToken(a, o, e) },
	} {
		if code := fn([]string{"--help"}, &outBuf, &errBuf); code != 0 {
			t.Fatalf("expected --help exit 0, got %d (stderr=%s)", code, errBuf.String())
		}
	}
}
