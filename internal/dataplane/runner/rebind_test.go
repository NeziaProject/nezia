// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func TestApplyRebindCPFailClosedOnProbeFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	envPath := filepath.Join(dir, "agent.env")
	pkiDir := filepath.Join(dir, "pki")
	origEnv := "NEZIA_ENDPOINT=https://198.51.100.1:8443\nNEZIA_AGENT_TOKEN=tok-old\n"
	if err := os.WriteFile(envPath, []byte(origEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := ApplyRebindCP(context.Background(), &agentv1.RebindCPSpec{
		RequestID: "req-fail",
		NewURL:    "https://203.0.113.5:8443",
	}, envPath, pkiDir, func(_ context.Context, _ *agentv1.ClientConfig) error {
		return errors.New("connection refused")
	})
	if err == nil {
		t.Fatal("expected probe failure error")
	}

	got, readErr := os.ReadFile(envPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != origEnv {
		t.Fatalf("live agent.env was mutated despite failed probe:\n%s", string(got))
	}
	if _, statErr := os.Stat(envPath + ".bak"); !os.IsNotExist(statErr) {
		t.Fatalf("backup file should not be created when probe fails")
	}
}

func TestApplyRebindCPSucceedsWithBackupAndAtomicUpdate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	envPath := filepath.Join(dir, "agent.env")
	pkiDir := filepath.Join(dir, "pki")
	origEnv := "NEZIA_ENDPOINT=https://198.51.100.1:8443\nNEZIA_AGENT_TOKEN=tok-old\nCUSTOM_FLAG=1\n"
	if err := os.WriteFile(envPath, []byte(origEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	var probedEndpoint, probedToken string
	detail, err := ApplyRebindCP(context.Background(), &agentv1.RebindCPSpec{
		RequestID: "req-ok",
		NewURL:    "https://203.0.113.5:8443",
		CACertPEM: "-----BEGIN CERTIFICATE-----\nTESTCA\n-----END CERTIFICATE-----",
	}, envPath, pkiDir, func(_ context.Context, cfg *agentv1.ClientConfig) error {
		probedEndpoint = cfg.Endpoint
		probedToken = cfg.NodeToken
		if cfg.CACertPath == "" {
			return errors.New("missing staged CA cert path during probe")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ApplyRebindCP: %v", err)
	}
	if detail != "rebind_cp:https://203.0.113.5:8443" {
		t.Fatalf("detail = %q", detail)
	}
	if probedEndpoint != "https://203.0.113.5:8443" || probedToken != "tok-old" {
		t.Fatalf("unexpected probe target: %q token=%q", probedEndpoint, probedToken)
	}

	got, _ := os.ReadFile(envPath)
	if !strings.Contains(string(got), "NEZIA_ENDPOINT=https://203.0.113.5:8443") ||
		!strings.Contains(string(got), "CUSTOM_FLAG=1") ||
		!strings.Contains(string(got), "NEZIA_CA_CERT="+filepath.Join(pkiDir, "ca.crt")) {
		t.Fatalf("unexpected updated agent.env:\n%s", string(got))
	}
	bak, _ := os.ReadFile(envPath + ".bak")
	if string(bak) != origEnv {
		t.Fatalf("unexpected agent.env.bak:\n%s", string(bak))
	}
}

func TestApplyRebindCPLegacyEnvFallbackAndUnitPathDetect(t *testing.T) {
	dir := t.TempDir()
	legacyEnv := filepath.Join(dir, "legacy-agent.env")
	unitPath := filepath.Join(dir, "nezia-agent.service")
	if err := os.WriteFile(unitPath, []byte("[Service]\nEnvironmentFile=-"+legacyEnv+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyEnv, []byte("NEZIA_AGENT_MP_ENDPOINT=https://198.51.100.1:8443\nNEZIA_AGENT_TOKEN=tok-legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := detectActiveAgentEnvPath(unitPath, filepath.Join(dir, "missing.env"), legacyEnv); got != legacyEnv {
		t.Fatalf("detectActiveAgentEnvPath = %q, want %q", got, legacyEnv)
	}

	t.Setenv("NEZIA_CA_CERT", "/etc/nezia-agent/pki/ca.crt")
	t.Setenv("NEZIA_CLIENT_CERT", "/etc/nezia-agent/pki/agent.crt")
	t.Setenv("NEZIA_CLIENT_KEY", "/etc/nezia-agent/pki/agent.key")

	var gotCfg *agentv1.ClientConfig
	_, err := ApplyRebindCP(context.Background(), &agentv1.RebindCPSpec{
		RequestID: "req-legacy",
		NewURL:    "https://203.0.113.5:8443",
	}, legacyEnv, filepath.Join(dir, "pki"), func(_ context.Context, cfg *agentv1.ClientConfig) error {
		gotCfg = cfg
		return nil
	})
	if err != nil {
		t.Fatalf("ApplyRebindCP legacy fallback failed: %v", err)
	}
	if gotCfg == nil || gotCfg.CACertPath != "/etc/nezia-agent/pki/ca.crt" ||
		gotCfg.CertPath != "/etc/nezia-agent/pki/agent.crt" ||
		gotCfg.KeyPath != "/etc/nezia-agent/pki/agent.key" {
		t.Fatalf("expected os.Getenv fallback for mTLS paths, got %+v", gotCfg)
	}
	raw, _ := os.ReadFile(legacyEnv)
	if !strings.Contains(string(raw), "NEZIA_AGENT_MP_ENDPOINT=https://203.0.113.5:8443") ||
		!strings.Contains(string(raw), "NEZIA_ENDPOINT=https://203.0.113.5:8443") {
		t.Fatalf("expected both NEZIA_ENDPOINT and legacy NEZIA_AGENT_MP_ENDPOINT updated:\n%s", string(raw))
	}
}
