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
		ExitPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		PresharedKey:  "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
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

func TestRenderUplinkAWGConfStringClientParamsAndErrorSurface(t *testing.T) {
	t.Parallel()

	// Real node_interfaces.client_params JSON has stringified numbers & ranges (P0-4).
	realClientParams := []byte(`{
		"Jc": "7",
		"Jmin": "38",
		"Jmax": "412",
		"S1": "54",
		"S2": "54",
		"S3": "54",
		"S4": "54",
		"H1": "1",
		"H2": "2",
		"H3": "3",
		"H4": "4",
		"HeaderProtectionKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"ContentPaddingAddition": "0-63",
		"RekeyAfterTime": "107-126",
		"RekeyTimeout": "4-7",
		"RejectAfterTime": "155-182",
		"KeepaliveTimeout": "7-16",
		"MaxHandshakeAttempts": "16-22",
		"RandomTrailers": "on",
		"DisableCookies": "on",
		"I1": "<b 0xc300000001aabb>",
		"I2": "<r 48>",
		"I3": "<t><r 16>",
		"I4": "<rc 20>",
		"I5": "<rd 12>"
	}`)

	dir := t.TempDir()
	spec := &agentv1.UplinkSpec{
		Name:          "awg-nl-bak",
		Managed:       true,
		Enabled:       true,
		AssignedIP:    "10.8.1.251/32",
		ExitEndpoint:  "198.51.100.21:443",
		ExitPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		AWGParams:     realClientParams,
	}
	if _, _, err := EnsureOnHostConfig(dir, spec); err != nil {
		t.Fatalf("EnsureOnHostConfig real client_params: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "awg-nl-bak.conf"))
	if err != nil {
		t.Fatal(err)
	}
	conf := string(raw)
	for _, want := range []string{
		"Jc = 7",
		"Jmin = 38",
		"Jmax = 412",
		"S1 = 54",
		"S4 = 54",
		"HeaderProtectionKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"ContentPaddingAddition = 0-63",
		"RekeyAfterTime = 107-126",
		"RekeyTimeout = 4-7",
		"RejectAfterTime = 155-182",
		"KeepaliveTimeout = 7-16",
		"MaxHandshakeAttempts = 16-22",
		"RandomTrailers = on",
		"DisableCookies = on",
		"I1 = <b 0xc300000001aabb>",
		"I5 = <rd 12>",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("rendered uplink conf missing %q:\n%s", want, conf)
		}
	}

	// Malformed JSON must fail loudly instead of writing a stripped config.
	badSpec := *spec
	badSpec.Name = "awg-bad"
	badSpec.AWGParams = []byte(`{"Jc": invalid}`)
	if _, _, badErr := EnsureOnHostConfig(dir, &badSpec); badErr == nil {
		t.Fatal("expected error for invalid awg_params JSON")
	}

	// Standalone table inet nezia_uplink (P1-2 + H-11: MSS clamping must precede accept).
	nftDoc, err := RenderUplinkNFT([]string{"awg-nl", "awg-nl-bak"})
	if err != nil {
		t.Fatalf("RenderUplinkNFT: %v", err)
	}
	for _, want := range []string{
		"table inet nezia_uplink",
		`oifname { "awg-nl", "awg-nl-bak" } meta mark set 0x4e5a accept`,
		`oifname { "awg-nl", "awg-nl-bak" } masquerade`,
		`tcp option maxseg size set rt mtu`,
	} {
		if !strings.Contains(nftDoc, want) {
			t.Fatalf("RenderUplinkNFT missing %q:\n%s", want, nftDoc)
		}
	}
	if strings.Index(nftDoc, "tcp option maxseg size set rt mtu") > strings.Index(nftDoc, "meta mark set 0x4e5a accept") {
		t.Fatalf("H-11 regression: MSS clamping must appear BEFORE accept:\n%s", nftDoc)
	}

	// C-05: reject path traversal in uplink name and newline injection in ExitEndpoint.
	badName := *spec
	badName.Name = "../../etc/passwd"
	if _, _, err := EnsureOnHostConfig(dir, &badName); err == nil {
		t.Fatal("expected error for path-traversal uplink name")
	}
	badEP := *spec
	badEP.Name = "awg-inject"
	badEP.ExitEndpoint = "198.51.100.21:443\nPostUp = id"
	if _, _, err := EnsureOnHostConfig(dir, &badEP); err == nil {
		t.Fatal("expected error for newline injection in exit_endpoint")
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
	mgr := &Manager{ConfDir: t.TempDir(), Runner: cmd, NFTApply: func(context.Context, string) error { return nil }}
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

func TestManagedUplinkEnablesAndDisablesSystemdUnit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cmd := &fakeCmdRunner{}
	mgr := &Manager{ConfDir: t.TempDir(), Runner: cmd, NFTApply: func(context.Context, string) error { return nil }}

	pol := &agentv1.UplinksPolicy{
		Enabled: true,
		Uplinks: []agentv1.UplinkSpec{
			{
				Name:          "awg-nl-bak",
				Priority:      2,
				Managed:       true,
				Enabled:       true,
				AssignedIP:    "10.8.1.251/32",
				ExitEndpoint:  "198.51.100.21:443",
				ExitPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			{
				Name:          "awg-off",
				Priority:      3,
				Managed:       true,
				Enabled:       false,
				AssignedIP:    "10.8.1.252/32",
				ExitEndpoint:  "198.51.100.22:443",
				ExitPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
		},
	}
	if _, errs, err := mgr.EnsureInterfaces(ctx, pol); err != nil || len(errs) != 0 {
		t.Fatalf("EnsureInterfaces: errs=%v err=%v", errs, err)
	}
	joined := strings.Join(cmd.cmds, "\n")
	if !strings.Contains(joined, "systemctl enable awg-quick@awg-nl-bak") {
		t.Fatalf("expected systemctl enable for managed enabled uplink, got:\n%s", joined)
	}
	if !strings.Contains(joined, "systemctl disable awg-quick@awg-off") {
		t.Fatalf("expected systemctl disable for managed disabled uplink, got:\n%s", joined)
	}
}
