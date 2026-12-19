// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"errors"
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
