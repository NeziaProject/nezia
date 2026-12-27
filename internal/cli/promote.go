// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// PromoteResult summarizes Control Plane promotion actions performed on a restored data directory.
type PromoteResult struct {
	ClearedCPOTANodeID bool
	RotatedMTLSLeaf    bool
	PreservedRootCA    bool
	MTLSAddr           string
}

// RunPromoteCP implements `nezia promote-cp` to promote a restored backup onto a new Control Plane host (F-03).
func RunPromoteCP(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia promote-cp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	mtlsAddr := fs.String("mtls-addr", "", "Optional Fleet mTLS bind address to persist (e.g. :8443)")
	noRestart := fs.Bool("no-restart", false, "Do not restart nezia.service after promotion")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := NewPrinter(stdout)
	p.Banner("Promote Control Plane Host", *dataDir)

	res, err := PromoteControlPlane(ctx, *dataDir, strings.TrimSpace(*mtlsAddr))
	if err != nil {
		p.Err("promote-cp failed: %v", err)
		return 1
	}
	printPromoteSummary(p, res)
	if !*noRestart && os.Geteuid() == 0 {
		_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia.service").Run()
		p.OK("Restarted nezia.service")
	}
	return 0
}

// PromoteControlPlane clears stale cp_ota_node_id bindings and rotates only the leaf
// fleet mTLS server cert while keeping Root CA (ca.crt/ca.key) intact so existing
// remote agents trust the promoted Control Plane without re-issuing client certs.
func PromoteControlPlane(ctx context.Context, dataDir, mtlsAddr string) (*PromoteResult, error) {
	dbPath := filepath.Join(dataDir, "nezia.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	defer func() { _ = db.Close() }()

	res := &PromoteResult{MTLSAddr: strings.TrimSpace(mtlsAddr)}
	if err := db.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   fleet.SettingCPOTANodeID,
		Value: "",
	}); err != nil {
		return nil, fmt.Errorf("clear cp_ota_node_id: %w", err)
	}
	res.ClearedCPOTANodeID = true

	if res.MTLSAddr != "" {
		if err := db.UpsertSetting(ctx, &domain.SystemSetting{
			Key:   fleet.SettingFleetMTLSAddr,
			Value: res.MTLSAddr,
		}); err != nil {
			return nil, fmt.Errorf("persist fleet_mtls_addr: %w", err)
		}
	}

	pkiDir := filepath.Join(dataDir, "pki")
	if _, err := os.Stat(filepath.Join(pkiDir, "ca.crt")); err == nil {
		if _, kErr := os.Stat(filepath.Join(pkiDir, "ca.key")); kErr == nil {
			res.PreservedRootCA = true
		}
	}
	for _, leaf := range []string{"nezia-fleet-mtls.crt", "nezia-fleet-mtls.key"} {
		full := filepath.Join(pkiDir, leaf)
		if _, sErr := os.Stat(full); sErr == nil {
			_ = os.Rename(full, full+".bak")
			res.RotatedMTLSLeaf = true
		}
	}
	return res, nil
}

func printPromoteSummary(p *Printer, res *PromoteResult) {
	p.OK("Cleared stale cp_ota_node_id binding (new local CP will auto-bind on startup)")
	if res.PreservedRootCA {
		p.OK("Preserved Fleet Root CA (ca.crt + ca.key) — existing remote agents remain trusted")
	}
	if res.RotatedMTLSLeaf {
		p.OK("Archived stale fleet mTLS leaf cert — will regenerate with new host IP/DNS SANs on start")
	}
	if res.MTLSAddr != "" {
		p.OK("Persisted Fleet mTLS listen address: %s", res.MTLSAddr)
	}
}
