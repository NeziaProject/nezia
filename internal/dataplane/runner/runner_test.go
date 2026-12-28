// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type stubTransport struct {
	state   *agentv1.DesiredState
	etag    string
	reports []*agentv1.Report
	notMod  bool
}

func (s *stubTransport) Register(_ context.Context, _ *agentv1.RegisterRequest) (*agentv1.RegisterResponse, error) {
	return &agentv1.RegisterResponse{NodeID: "node-1", PollIntervalSeconds: 15}, nil
}

func (s *stubTransport) FetchDesiredState(_ context.Context, etag string) (*agentv1.DesiredState, string, error) {
	if s.notMod || (etag != "" && etag == s.etag) {
		return nil, etag, agentv1.ErrNotModified
	}
	return s.state, s.etag, nil
}

func (s *stubTransport) PostReport(_ context.Context, rep *agentv1.Report) error {
	s.reports = append(s.reports, rep)
	return nil
}

type stubApplier struct {
	err     error
	outcome *ApplyOutcome
}

func (a *stubApplier) Apply(_ context.Context, _ *agentv1.DesiredState) (*ApplyOutcome, error) {
	if a.err != nil {
		return nil, a.err
	}
	return a.outcome, nil
}

func TestRunnerStepSuccessAndErrorPreservesGeneration(t *testing.T) {
	t.Parallel()

	tr := &stubTransport{
		state: &agentv1.DesiredState{Generation: 3, State: agentv1.StateActive},
		etag:  `"g3"`,
	}
	ap := &stubApplier{outcome: &ApplyOutcome{
		Containers:    []agentv1.ContainerStatus{{Name: "awg0", Status: "running"}},
		ExternalPeers: []agentv1.AdoptedPeer{{PublicKey: "ext-1"}},
		Detail:        "awg0 +1/-0 peers",
	}}
	r := New(tr, ap, nil, &Config{
		Discover:     func(context.Context) []agentv1.AdoptedInstance { return nil },
		CollectAudit: func(context.Context) *agentv1.AuditReport { return &agentv1.AuditReport{Score: "optimal"} },
		CollectStats: func(context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) { return nil, nil },
	})

	r.Step(context.Background())
	if len(tr.reports) != 1 || tr.reports[0].ReconciledGeneration != 3 || len(tr.reports[0].ExternalPeers) != 1 {
		t.Fatalf("unexpected report 1: %+v", tr.reports)
	}

	// Next generation fails -> generation must NOT advance (ADR-0005)
	tr.state = &agentv1.DesiredState{Generation: 4, State: agentv1.StateActive}
	tr.etag = `"g4"`
	ap.err = errors.New("syncconf failed")
	r.Step(context.Background())
	if len(tr.reports) != 2 || tr.reports[1].ReconciledGeneration != 3 || tr.reports[1].Health != agentv1.HealthError {
		t.Fatalf("failed apply must not advance generation: %+v", tr.reports[1])
	}
}

func TestRunnerPullSelfUpdateSHA256AndRestart(t *testing.T) {
	t.Parallel()
	const ver = "1.3.0"
	asset := fmt.Sprintf("nezia-agent_%s_%s_%s.tar.gz", ver, runtime.GOOS, runtime.GOARCH)
	goodScript := []byte("#!/bin/sh\necho nezia-agent v1.3.0\n")

	var tarBuf bytes.Buffer
	gz := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "nezia-agent", Mode: 0o755, Size: int64(len(goodScript))})
	_, _ = tw.Write(goodScript)
	_ = tw.Close()
	_ = gz.Close()
	tarBytes := tarBuf.Bytes()

	tamper := true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/NeziaProject/nezia/releases/download/v1.3.0/checksums.txt":
			sum := sha256.Sum256(tarBytes)
			h := hex.EncodeToString(sum[:])
			if tamper {
				h = strings.Repeat("0", 64)
			}
			_, _ = fmt.Fprintf(w, "%s  %s\n", h, asset)
		case "/NeziaProject/nezia/releases/download/v1.3.0/" + asset:
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	targetPath := filepath.Join(t.TempDir(), "nezia-agent")
	orig := []byte("#!/bin/sh\necho nezia-agent v1.2.0\n")
	if err := os.WriteFile(targetPath, orig, 0o755); err != nil {
		t.Fatalf("seed binary: %v", err)
	}

	restarted := false
	tr := &stubTransport{
		state: &agentv1.DesiredState{Generation: 5, State: agentv1.StateActive, TargetAgentVersion: "v1.3.0"},
		etag:  `"g5"`,
	}
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, &Config{
		Discover:     func(context.Context) []agentv1.AdoptedInstance { return nil },
		CollectAudit: func(context.Context) *agentv1.AuditReport { return &agentv1.AuditReport{Score: "optimal"} },
		CollectStats: func(context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) { return nil, nil },
		SelfUpdater: func(ctx context.Context, targetVersion string) (bool, string, error) {
			return SelfUpdate(ctx, targetVersion, &SelfUpdateConfig{
				DownloadBase:   ts.URL,
				TargetPath:     targetPath,
				BinaryName:     "nezia-agent",
				CurrentVersion: "1.2.0",
				HTTPClient:     ts.Client(),
			})
		},
		OnRestart: func() { restarted = true },
	})

	// 1. Tampered checksum fails closed without restarting or mutating binary.
	r.Step(context.Background())
	if restarted || len(tr.reports) != 1 || tr.reports[0].Health != agentv1.HealthError {
		t.Fatalf("expected fail-closed checksum rejection, restarted=%v reports=%+v", restarted, tr.reports)
	}
	if got, _ := os.ReadFile(targetPath); !bytes.Equal(got, orig) {
		t.Fatal("existing binary modified after checksum mismatch")
	}

	// 2. Valid checksum replaces binary, reports success, and triggers restart hook.
	tamper = false
	tr.etag = `"g6"`
	tr.state.Generation = 6
	r.Step(context.Background())
	if !restarted {
		t.Fatal("expected OnRestart hook after successful self-update")
	}
	if len(tr.reports) != 2 || tr.reports[1].Health != agentv1.HealthHealthy {
		t.Fatalf("unexpected report 2: %+v", tr.reports[1])
	}
	if got, _ := os.ReadFile(targetPath); !bytes.Equal(got, goodScript) {
		t.Fatalf("upgraded binary mismatch: %q", string(got))
	}
}

func TestRunnerPullAWGSetupAndDedup(t *testing.T) {
	t.Parallel()
	runs := 0
	tr := &stubTransport{
		state: &agentv1.DesiredState{
			Generation: 7,
			State:      agentv1.StateActive,
			SetupAWG: &agentv1.AWGSetupSpec{
				RequestID:     "req-1",
				InterfaceName: "awg0",
				ListenPort:    44820,
				Script:        "#!/usr/bin/env bash\necho ok\n",
			},
		},
		etag: `"g7-awg-req-1"`,
	}
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, &Config{
		Discover:     func(context.Context) []agentv1.AdoptedInstance { return nil },
		CollectAudit: func(context.Context) *agentv1.AuditReport { return &agentv1.AuditReport{Score: "optimal"} },
		CollectStats: func(context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) { return nil, nil },
		AWGSetup: func(_ context.Context, spec *agentv1.AWGSetupSpec) (string, error) {
			runs++
			return "awg-setup:ready " + spec.InterfaceName, nil
		},
	})

	r.Step(context.Background())
	if runs != 1 {
		t.Fatalf("expected AWGSetup called once, got %d", runs)
	}
	// Progress report + final report = 2 reports.
	if len(tr.reports) != 2 || tr.reports[1].Health != agentv1.HealthHealthy {
		t.Fatalf("unexpected reports: %+v", tr.reports)
	}
	if len(tr.reports[1].ProvisioningResults) == 0 || !strings.Contains(tr.reports[1].ProvisioningResults[0].Detail, "awg-setup:ready awg0") {
		t.Fatalf("expected awg-setup ready detail, got %+v", tr.reports[1].ProvisioningResults)
	}

	// Same RequestID must NOT re-execute even if generation advances.
	tr.state.Generation = 8
	tr.etag = `"g8"`
	r.Step(context.Background())
	if runs != 1 {
		t.Fatalf("duplicate RequestID re-executed AWGSetup: runs=%d", runs)
	}
}

func TestRunnerAWGSetupKernelUpgradeRebootsWithoutAdvancingGen(t *testing.T) {
	t.Parallel()
	rebooted := false
	tr := &stubTransport{
		state: &agentv1.DesiredState{
			Generation: 5,
			State:      agentv1.StateActive,
			SetupAWG: &agentv1.AWGSetupSpec{
				RequestID:              "req-reboot-1",
				Engine:                 "kernel",
				UpgradeKernelAndReboot: true,
				InterfaceName:          "awg0",
				ListenPort:             41234,
			},
		},
		etag: `"g5-reboot"`,
	}
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, &Config{
		Discover:     func(context.Context) []agentv1.AdoptedInstance { return nil },
		CollectAudit: func(context.Context) *agentv1.AuditReport { return &agentv1.AuditReport{Score: "optimal"} },
		CollectStats: func(context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) { return nil, nil },
		AWGSetup: func(ctx context.Context, spec *agentv1.AWGSetupSpec) (string, error) {
			return runAWGSetupScript(ctx, "#!/usr/bin/env bash\nexit 76\n", spec)
		},
		OnReboot: func(context.Context) error {
			rebooted = true
			return nil
		},
	})
	r.generation = 4

	r.Step(context.Background())
	if !rebooted {
		t.Fatal("expected OnReboot to be triggered on exit 76")
	}
	if r.generation != 4 {
		t.Fatalf("expected generation to remain 4 until post-reboot DKMS finishes, got %d", r.generation)
	}
	if len(tr.reports) != 2 || tr.reports[1].ReconciledGeneration != 4 || !strings.Contains(tr.reports[1].ProvisioningResults[0].Detail, "rebooting") {
		t.Fatalf("unexpected reboot reports: %+v", tr.reports)
	}
}

func TestRunnerPullControlPlaneOTAReportBeforeRestart(t *testing.T) {
	t.Parallel()
	const ver = "1.6.0"
	asset := fmt.Sprintf("nezia_%s_%s_%s.tar.gz", ver, runtime.GOOS, runtime.GOARCH)
	goodBin := []byte("#!/bin/sh\necho nezia 1.6.0\n")

	var tarBuf bytes.Buffer
	gz := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "nezia", Mode: 0o755, Size: int64(len(goodBin))})
	_, _ = tw.Write(goodBin)
	_ = tw.Close()
	_ = gz.Close()
	tarBytes := tarBuf.Bytes()

	tamper := true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/NeziaProject/nezia/releases/download/v1.6.0/checksums.txt":
			sum := sha256.Sum256(tarBytes)
			h := hex.EncodeToString(sum[:])
			if tamper {
				h = strings.Repeat("f", 64)
			}
			_, _ = fmt.Fprintf(w, "%s  %s\n", h, asset)
		case "/NeziaProject/nezia/releases/download/v1.6.0/" + asset:
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	cpPath := filepath.Join(t.TempDir(), "nezia")
	orig := []byte("#!/bin/sh\necho nezia 1.5.1\n")
	if err := os.WriteFile(cpPath, orig, 0o755); err != nil {
		t.Fatalf("seed cp binary: %v", err)
	}

	var order []string
	tr := &stubTransport{
		state: &agentv1.DesiredState{Generation: 9, State: agentv1.StateActive, TargetControlPlaneVersion: "v1.6.0"},
		etag:  `"g9-cp"`,
	}
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, &Config{
		Discover:     func(context.Context) []agentv1.AdoptedInstance { return nil },
		CollectAudit: func(context.Context) *agentv1.AuditReport { return &agentv1.AuditReport{Score: "optimal"} },
		CollectStats: func(context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) { return nil, nil },
		CPUpdater: func(ctx context.Context, targetVersion string) (bool, bool, string, error) {
			return SelfUpdateControlPlane(ctx, targetVersion, &SelfUpdateConfig{
				DownloadBase:   ts.URL,
				TargetPath:     cpPath,
				CurrentVersion: "1.5.1",
				HTTPClient:     ts.Client(),
			})
		},
		OnRestartCP: func(_ context.Context) error {
			order = append(order, fmt.Sprintf("restart-cp:reports=%d", len(tr.reports)))
			return nil
		},
	})

	// 1. Checksum mismatch fails closed without touching binary or restarting CP.
	r.Step(context.Background())
	if len(order) != 0 || len(tr.reports) != 1 || tr.reports[0].Health != agentv1.HealthError ||
		len(tr.reports[0].ProvisioningResults) == 0 || !strings.HasPrefix(tr.reports[0].ProvisioningResults[0].Detail, "cp self-update:") {
		t.Fatalf("expected fail-closed cp checksum rejection, order=%v reports=%+v", order, tr.reports)
	}
	if got, _ := os.ReadFile(cpPath); !bytes.Equal(got, orig) {
		t.Fatal("cp binary mutated on checksum mismatch")
	}

	// 2. Valid checksum replaces cp binary, posts report FIRST, then restarts nezia.service.
	tamper = false
	tr.etag = `"g10-cp"`
	tr.state.Generation = 10
	r.Step(context.Background())
	if len(order) != 1 || order[0] != "restart-cp:reports=2" {
		t.Fatalf("expected report posted before restart-cp, got %v", order)
	}
	if got, _ := os.ReadFile(cpPath); !bytes.Equal(got, goodBin) {
		t.Fatalf("cp binary mismatch after upgrade: %q", string(got))
	}
}

func TestAgentOTADropInForcesRestartOnExit75(t *testing.T) {
	t.Parallel()
	if !strings.Contains(agentOTADropInBody, "SuccessExitStatus=75 76") {
		t.Fatalf("agentOTADropInBody missing SuccessExitStatus=75 76:\n%s", agentOTADropInBody)
	}
	// N-7 regression guard: systemd suppresses Restart=on-failure for codes listed in
	// SuccessExitStatus= unless RestartForceExitStatus= is also set.
	if !strings.Contains(agentOTADropInBody, "RestartForceExitStatus=75 76") {
		t.Fatalf("agentOTADropInBody missing RestartForceExitStatus=75 76:\n%s", agentOTADropInBody)
	}
	v1112Unit := "[Service]\nProtectSystem=no\nCapabilityBoundingSet=~\nReadWritePaths=-/etc/nezia\nSuccessExitStatus=75 76\n"
	if unitHasRequiredAgentDirectives(v1112Unit) {
		t.Fatal("v1.11.2 unit without RestartForceExitStatus=75 must trigger drop-in self-heal")
	}
	v1121Unit := v1112Unit + "RestartForceExitStatus=75 76\n"
	if !unitHasRequiredAgentDirectives(v1121Unit) {
		t.Fatal("v1.12.1 unit with RestartForceExitStatus=75 should not require drop-in")
	}
}
