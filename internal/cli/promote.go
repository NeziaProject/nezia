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

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// PromoteOptions tunes Control Plane promotion after backup restore (F-03, P1-1, v1.12).
type PromoteOptions struct {
	MTLSAddr           string
	EnrolLocal         bool
	EnsureServiceToken bool
	ServeEnvPath       string
	AgentEnvPath       string // Optional override; defaults to existing /etc/nezia/agent.env or /etc/nezia-agent/agent.env
	LocalName          string // Optional override; defaults to os.Hostname()
}

// PromoteResult summarizes Control Plane promotion actions performed on a restored data directory.
type PromoteResult struct {
	ClearedCPOTANodeID  bool
	RotatedMTLSLeaf     bool
	PreservedRootCA     bool
	MTLSAddr            string
	EnrolledLocalAgent  bool
	LocalNodeName       string
	AgentEnvPath        string
	EnsuredServiceToken bool
	OrphanedLocalPeers  int
}

// RunPromoteCP implements `nezia promote-cp` to promote a restored backup onto a new Control Plane host (F-03).
func RunPromoteCP(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia promote-cp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Control Plane data directory")
	mtlsAddr := fs.String("mtls-addr", "", "Fleet mTLS bind address to persist (e.g. :8443 or auto)")
	enrolLocal := fs.Bool("enrol-local", true, "Re-enrol local nezia-agent into restored DB when agent.env exists")
	ensureSvcTok := fs.Bool("ensure-service-token", true, "Ensure NEZIA_SERVICE_TOKEN exists in serve.env for CLI/API automation")
	noRestart := fs.Bool("no-restart", false, "Do not restart nezia/nezia-agent services after promotion")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := NewPrinter(stdout)
	p.Banner("Promote Control Plane Host", *dataDir)

	res, err := PromoteControlPlaneWithOptions(ctx, *dataDir, &PromoteOptions{
		MTLSAddr:           strings.TrimSpace(*mtlsAddr),
		EnrolLocal:         *enrolLocal,
		EnsureServiceToken: *ensureSvcTok,
	})
	if err != nil {
		p.Err("promote-cp failed: %v", err)
		return 1
	}
	fixDataDirOwnerIfRoot(ctx, *dataDir)
	printPromoteSummary(p, res)
	if !*noRestart && os.Geteuid() == 0 {
		_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia.service").Run()
		p.OK("Restarted nezia.service")
		if res.EnrolledLocalAgent {
			_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia-agent.service").Run()
			p.OK("Restarted nezia-agent.service")
		}
	}
	return 0
}

// PromoteControlPlane clears stale cp_ota_node_id bindings and rotates only the leaf
// fleet mTLS server cert while keeping Root CA (ca.crt/ca.key) intact so existing
// remote agents trust the promoted Control Plane without re-issuing client certs.
func PromoteControlPlane(ctx context.Context, dataDir, mtlsAddr string) (*PromoteResult, error) {
	return PromoteControlPlaneWithOptions(ctx, dataDir, &PromoteOptions{MTLSAddr: mtlsAddr})
}

// PromoteControlPlaneWithOptions performs F-03 Control Plane promotion with optional
// automatic local agent re-enrolment (P1-1).
func PromoteControlPlaneWithOptions(ctx context.Context, dataDir string, opts *PromoteOptions) (*PromoteResult, error) {
	if opts == nil {
		opts = &PromoteOptions{}
	}
	dbPath := filepath.Join(dataDir, "nezia.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	defer func() { _ = db.Close() }()

	resolvedMTLS := resolvePromoteMTLSAddr(ctx, opts.MTLSAddr)
	res := &PromoteResult{MTLSAddr: resolvedMTLS}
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

	if opts.EnrolLocal {
		envPath := detectLocalAgentEnvPath(opts.AgentEnvPath)
		if envPath != "" {
			nodeName, enrolErr := enrolLocalAgentForPromote(ctx, db, envPath, opts.LocalName)
			if enrolErr != nil {
				return nil, fmt.Errorf("re-enrol local agent (%s): %w", envPath, enrolErr)
			}
			res.EnrolledLocalAgent = true
			res.LocalNodeName = nodeName
			res.AgentEnvPath = envPath
		}
	}
	if opts.EnsureServiceToken {
		envPath := defaultStr(opts.ServeEnvPath, defaultServeEnvPath)
		if _, sErr := os.Stat(envPath); sErr == nil || opts.ServeEnvPath != "" {
			if _, changed, tErr := ManageServiceToken(envPath, "ensure"); tErr == nil {
				res.EnsuredServiceToken = changed
			}
		}
	}
	res.OrphanedLocalPeers = countOrphanedLocalPeers(ctx, db)
	return res, nil
}

func detectLocalAgentEnvPath(override string) string {
	if s := strings.TrimSpace(override); s != "" {
		if _, err := os.Stat(s); err == nil {
			return s
		}
		return ""
	}
	for _, cand := range []string{"/etc/nezia/agent.env", "/etc/nezia-agent/agent.env"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return ""
}

func enrolLocalAgentForPromote(ctx context.Context, db *sqlite.DB, envPath, nameOverride string) (string, error) {
	nodeName := resolveNodeName(nameOverride)
	agentTok, err := auth.RandomToken(32)
	if err != nil {
		return "", err
	}
	if existing, getErr := db.GetNodeByName(ctx, nodeName); getErr == nil {
		existing.AgentTokenHash = auth.HashToken(agentTok)
		existing.Status = domain.NodeStatusActive
		if uErr := db.UpdateNode(ctx, existing); uErr != nil {
			return "", uErr
		}
	} else {
		n := &domain.Node{
			Name:           nodeName,
			Role:           domain.NodeRoleStandalone,
			Status:         domain.NodeStatusActive,
			Engine:         domain.EngineKernel,
			AgentTokenHash: auth.HashToken(agentTok),
		}
		if cErr := db.CreateNode(ctx, n); cErr != nil {
			return "", cErr
		}
	}

	if raw, rErr := os.ReadFile(envPath); rErr == nil { //nolint:gosec // controlled agent env path
		_ = os.WriteFile(envPath+".bak", raw, 0o600)
	}
	agentEnv := RenderEnvFile([][2]string{
		{"NEZIA_ENDPOINT", "unix://" + defaultUnixSock},
		{"NEZIA_AGENT_TOKEN", agentTok},
	})
	if err := WriteFileAtomic(envPath, agentEnv, 0o600); err != nil {
		return "", err
	}
	return nodeName, nil
}

func fixDataDirOwnerIfRoot(ctx context.Context, dataDir string) {
	if os.Geteuid() != 0 {
		return
	}
	if uid, gid, err := ensureNeziaUser(ctx); err == nil {
		_ = chownRecursive(dataDir, uid, gid)
	}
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
	if res.EnrolledLocalAgent {
		p.OK("Re-enrolled local agent (%s) in %s via %s", res.LocalNodeName, res.AgentEnvPath, "unix://"+defaultUnixSock)
	}
	if res.OrphanedLocalPeers > 0 {
		p.Warn("Detected %d local AWG peer(s) not present in restored DB (e.g. bootstrap placeholder) — remove unused Adopted Peer(s) in WebUI or bootstrap with --no-default-peer", res.OrphanedLocalPeers)
	}
}
