// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// RunStatus prints a concise operational overview of local Nezia services and security posture.
func RunStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	loopback := fs.String("loopback", detectConfiguredLoopback(defaultServeEnvPath), "Control Plane loopback address")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	p := NewPrinter(stdout)
	p.Banner("Control Plane Status", buildinfo.Summary("nezia"))
	p.KV("nezia.service", systemdState(ctx, "nezia.service"))
	p.KV("nezia-agent", systemdState(ctx, "nezia-agent.service"))

	if ver, ok := probeHealth(ctx, "http://"+*loopback+"/api/v1/health"); ok {
		p.OK("API Health: ok (version=%s)", ver)
	} else {
		p.Warn("API Health: unreachable on http://%s", *loopback)
	}

	sys := audit.InspectSystem(ctx)
	adopted := driver.DiscoverAdopted(ctx)
	instAudits := make([]agentv1.VPNInstanceAudit, 0, len(adopted))
	for i := range adopted {
		inst := &adopted[i]
		name := inst.Container
		if inst.Engine != "docker" {
			if iface := awg.IfaceName(inst.ConfigPath); iface != "" {
				name = iface
			}
		}
		va := agentv1.VPNInstanceAudit{
			Name:       name,
			Runtime:    inst.Engine,
			Protocol:   inst.Protocol,
			ListenPort: inst.ListenPort,
			PeersCount: len(inst.Peers),
		}
		if inst.Protocol == "awg" {
			va.Protocol = audit.DetectAWGMode(inst.Interface)
			va.Errors, va.Warnings = audit.LintAWGInterface(inst.Interface)
		}
		instAudits = append(instAudits, va)
	}
	score := audit.ComputeScore(&agentv1.AuditReport{System: sys, Instances: instAudits})
	p.KV("Dataplane Engine", string(driver.DetectEngine(ctx)))
	p.KV("Host Audit Score", fmt.Sprintf("%s (kernel %s)", score, sys.KernelVersion))

	p.KV("VPN Instances", fmt.Sprintf("%d detected", len(adopted)))
	for i := range adopted {
		inst := &adopted[i]
		va := &instAudits[i]
		if len(va.Errors) > 0 {
			p.Err("  %s [%s/%s %s] port=%d peers=%d — %s", va.Name, inst.Protocol, inst.Engine, va.Protocol, inst.ListenPort, len(inst.Peers), va.Errors[0])
		} else {
			p.OK("  %s [%s/%s %s] port=%d peers=%d", va.Name, inst.Protocol, inst.Engine, va.Protocol, inst.ListenPort, len(inst.Peers))
		}
	}
	printStatusAccessBlock(ctx, p, *loopback, defaultServeEnvPath, &sys, adopted)
	return 0
}

func detectConfiguredLoopback(envPath string) string {
	if v := strings.TrimSpace(os.Getenv("NEZIA_LOOPBACK_ADDR")); v != "" {
		return v
	}
	vals, _ := readKeyValFile(envPath)
	if v := strings.TrimSpace(vals["NEZIA_LOOPBACK_ADDR"]); v != "" {
		return v
	}
	return defaultLoopback
}

func systemdState(ctx context.Context, unit string) string {
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).Output()
	if err != nil {
		s := strings.TrimSpace(string(out))
		if s != "" {
			return s
		}
		return "inactive"
	}
	return strings.TrimSpace(string(out))
}

func probeHealth(ctx context.Context, healthURL string) (string, bool) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, http.NoBody)
	if err != nil {
		return "", false
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var body struct {
		Version string `json:"version"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return body.Version, true
}

func ensureNeziaUser(ctx context.Context) (uid, gid int, err error) {
	u, lookupErr := user.Lookup("nezia")
	if lookupErr != nil {
		if out, runErr := exec.CommandContext(ctx, "useradd", "--system", "--no-create-home", "--shell", "/usr/sbin/nologin", "nezia").CombinedOutput(); runErr != nil {
			return 0, 0, fmt.Errorf("create nezia user: %w (%s)", runErr, strings.TrimSpace(string(out)))
		}
		u, lookupErr = user.Lookup("nezia")
		if lookupErr != nil {
			return 0, 0, lookupErr
		}
	}
	uid, _ = strconv.Atoi(u.Uid)
	gid, _ = strconv.Atoi(u.Gid)
	return uid, gid, nil
}

func seedLocalState(ctx context.Context, dataDir, nodeName, endpoint string, role domain.NodeRole, engine domain.DataplaneEngine, safeMerge bool, hardenProfile string) (nodeID, agentTok, setupTok string, err error) {
	keyPath := filepath.Join(dataDir, "master.key")
	if _, statErr := os.Stat(keyPath); os.IsNotExist(statErr) {
		key, genErr := auth.GenerateMasterKey()
		if genErr != nil {
			return "", "", "", genErr
		}
		if wErr := WriteFileAtomic(keyPath, base64.RawStdEncoding.EncodeToString(key)+"\n", 0o600); wErr != nil {
			return "", "", "", wErr
		}
	}
	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return "", "", "", err
	}
	defer func() { _ = db.Close() }()

	agentTok, err = auth.RandomToken(32)
	if err != nil {
		return "", "", "", err
	}
	if existing, getErr := db.GetNodeByName(ctx, nodeName); getErr == nil {
		existing.AgentTokenHash = auth.HashToken(agentTok)
		existing.SafeMerge = safeMerge
		if role != "" {
			existing.Role = role
		}
		if engine != "" {
			existing.Engine = engine
		}
		if endpoint != "" {
			existing.Endpoint = endpoint
		}
		if hardenProfile != "" {
			existing.HardeningProfile = hardenProfile
		}
		if uErr := db.UpdateNode(ctx, existing); uErr != nil {
			return "", "", "", uErr
		}
		nodeID = existing.ID
	} else {
		n := &domain.Node{
			Name: nodeName, Role: role, Status: domain.NodeStatusActive,
			Engine: engine, SafeMerge: safeMerge, Endpoint: endpoint,
			HardeningProfile: hardenProfile,
			AgentTokenHash:   auth.HashToken(agentTok),
		}
		if cErr := db.CreateNode(ctx, n); cErr != nil {
			return "", "", "", cErr
		}
		nodeID = n.ID
	}
	if hardenProfile != "" {
		_, _ = db.BumpNodeGeneration(ctx, nodeID)
	}

	setupTok, err = auth.RandomToken(32)
	if err != nil {
		return "", "", "", err
	}
	if err := db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: auth.HashToken(setupTok),
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}); err != nil {
		return "", "", "", err
	}
	return nodeID, agentTok, setupTok, nil
}

func chownRecursive(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Never follow symlinks when recursively chowning state dirs (C-04).
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return os.Lchown(p, uid, gid)
	})
}

func waitHealth(ctx context.Context, healthURL string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, ok := probeHealth(ctx, healthURL); ok {
			return true
		}
		time.Sleep(350 * time.Millisecond)
	}
	return false
}
