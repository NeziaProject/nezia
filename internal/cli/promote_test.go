// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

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
