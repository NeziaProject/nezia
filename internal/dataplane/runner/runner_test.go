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
	r := New(tr, ap, nil, Config{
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
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, Config{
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
	r := New(tr, &stubApplier{outcome: &ApplyOutcome{}}, nil, Config{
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
