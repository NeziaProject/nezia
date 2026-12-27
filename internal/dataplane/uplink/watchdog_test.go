// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type fakeCmdRunner struct {
	mu   sync.Mutex
	cmds []string
}

func (f *fakeCmdRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := name + " " + strings.Join(args, " ")
	f.cmds = append(f.cmds, line)
	return "", nil
}

type fakeProber struct {
	mu      sync.Mutex
	results map[string]ProbeResult
}

func (p *fakeProber) Probe(_ context.Context, iface, _ string) ProbeResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.results[iface]
}

func (p *fakeProber) set(iface string, ok bool, rtt int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.results[iface] = ProbeResult{OK: ok, RTTMs: rtt}
}

func TestOnHostKeygenPreservesPrivateKeyAndTableOff(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	spec := &agentv1.UplinkSpec{
		Name:          "awg-nl-1",
		Managed:       true,
		Enabled:       true,
		AssignedIP:    "10.8.1.250/32",
		ExitEndpoint:  "198.51.100.20:443",
		ExitPublicKey: "exitPubKeyBase64==",
		PresharedKey:  "pskBase64==",
		AWGParams:     []byte(`{"jc":4,"jmin":40,"jmax":70,"s1":15,"s2":25,"h1":"100","mtu":1340}`),
	}

	pub1, changed1, err := EnsureOnHostConfig(dir, spec)
	if err != nil || !changed1 || pub1 == "" {
		t.Fatalf("first EnsureOnHostConfig: pub=%q changed=%v err=%v", pub1, changed1, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "awg-nl-1.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Table = off") || !strings.Contains(string(raw), "PersistentKeepalive = 25") {
		t.Fatalf("missing Table=off or keepalive:\n%s", string(raw))
	}

	// Second call must reuse the exact same on-host private key and be idempotent.
	pub2, changed2, err := EnsureOnHostConfig(dir, spec)
	if err != nil || changed2 || pub2 != pub1 {
		t.Fatalf("second EnsureOnHostConfig: pub=%q want %q changed=%v err=%v", pub2, pub1, changed2, err)
	}
}

func TestWatchdogHysteresisFailoverAndBlackholeKillSwitch(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cmd := &fakeCmdRunner{}
	prober := &fakeProber{results: map[string]ProbeResult{
		"awg-nl": {OK: true, RTTMs: 25},
		"awg-fi": {OK: true, RTTMs: 40},
	}}
	mgr := &Manager{ConfDir: t.TempDir(), Runner: cmd}
	wd := NewWatchdog(mgr, prober, nil)
	defer wd.Stop()

	pol := &agentv1.UplinksPolicy{
		Enabled:          true,
		Mode:             "auto",
		RoutingTable:     100,
		FWMark:           "0x10",
		KillSwitch:       true,
		CheckIntervalSec: 60,
		FailThreshold:    3,
		RecoverThreshold: 2,
		Uplinks: []agentv1.UplinkSpec{
			{Name: "awg-nl", Priority: 1, Managed: false, Enabled: true},
			{Name: "awg-fi", Priority: 2, Managed: false, Enabled: true},
		},
	}
	if err := wd.Apply(ctx, pol); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if snap := wd.Snapshot(); snap.ActiveUplink != "awg-nl" || snap.KillSwitchActive {
		t.Fatalf("expected awg-nl active initially, got %+v", snap)
	}

	// 2 failures must NOT trigger failover yet (FailThreshold=3).
	prober.set("awg-nl", false, 0)
	wd.CheckOnce(ctx)
	wd.CheckOnce(ctx)
	if snap := wd.Snapshot(); snap.ActiveUplink != "awg-nl" {
		t.Fatalf("expected hysteresis to keep awg-nl after 2 fails, got %q", snap.ActiveUplink)
	}

	// 3rd failure switches to backup awg-fi.
	wd.CheckOnce(ctx)
	if snap := wd.Snapshot(); snap.ActiveUplink != "awg-fi" {
		t.Fatalf("expected failover to awg-fi on 3rd fail, got %q", snap.ActiveUplink)
	}

	// All uplinks down -> active cleared & blackhole kill-switch active.
	prober.set("awg-fi", false, 0)
	wd.CheckOnce(ctx)
	wd.CheckOnce(ctx)
	wd.CheckOnce(ctx)
	if snap := wd.Snapshot(); snap.ActiveUplink != "" || !snap.KillSwitchActive {
		t.Fatalf("expected blackhole kill-switch when all down, got %+v", snap)
	}

	// Primary recovers after RecoverThreshold=2 successes.
	prober.set("awg-nl", true, 22)
	wd.CheckOnce(ctx)
	if snap := wd.Snapshot(); snap.ActiveUplink != "" {
		t.Fatalf("expected 1 ok not enough to recover (threshold=2), got %q", snap.ActiveUplink)
	}
	wd.CheckOnce(ctx)
	if snap := wd.Snapshot(); snap.ActiveUplink != "awg-nl" || snap.KillSwitchActive {
		t.Fatalf("expected awg-nl recovered after 2 ok checks, got %+v", snap)
	}
}
