// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package runner executes the pull-only ADR-0005 agent reconciliation loop
// shared by both `nezia agent` (local single-VDS) and `nezia-agent` (remote fleet nodes).
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/dataplane/relay"
)

// Transport is the narrow /agent/v1 client contract used by Runner.
type Transport interface {
	Register(ctx context.Context, req *agentv1.RegisterRequest) (*agentv1.RegisterResponse, error)
	FetchDesiredState(ctx context.Context, etag string) (*agentv1.DesiredState, string, error)
	PostReport(ctx context.Context, rep *agentv1.Report) error
}

// ApplyOutcome captures one desired-state reconcile pass.
type ApplyOutcome struct {
	Containers    []agentv1.ContainerStatus
	ExternalPeers []agentv1.AdoptedPeer
	Detail        string
}

// Applier applies a DesiredState onto the local host/Docker dataplane.
type Applier interface {
	Apply(ctx context.Context, st *agentv1.DesiredState) (*ApplyOutcome, error)
}

var agentCapabilities = []string{"awg-3.1", "xray-multi", "relay-v1", "adopt-v1", "safe-merge", "d47-docker-safe", "ota-self-update", "awg-setup"}

// Config configures the pull-only agent loop.
type Config struct {
	PollInterval time.Duration
	Discover     func(ctx context.Context) []agentv1.AdoptedInstance
	CollectAudit func(ctx context.Context) *agentv1.AuditReport
	CollectStats func(ctx context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat)
	SelfUpdater  func(ctx context.Context, targetVersion string) (upgraded bool, detail string, err error)
	AWGSetup     func(ctx context.Context, spec *agentv1.AWGSetupSpec) (detail string, err error)
	OnRestart    func()
}

// Runner coordinates register, poll, reconcile, and report cycles.
type Runner struct {
	client         Transport
	applier        Applier
	log            *slog.Logger
	cfg            Config
	etag           string
	generation     int64
	lastSetupReqID string
}

// New creates a Runner with sensible production defaults for discovery and audit.
func New(client Transport, applier Applier, log *slog.Logger, cfg Config) *Runner {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 30 * time.Second
	}
	if cfg.Discover == nil {
		cfg.Discover = driver.DiscoverAdopted
	}
	if cfg.CollectAudit == nil {
		cfg.CollectAudit = defaultCollectAudit
	}
	if cfg.CollectStats == nil {
		cfg.CollectStats = defaultCollectStats
	}
	if cfg.SelfUpdater == nil {
		cfg.SelfUpdater = func(ctx context.Context, targetVersion string) (bool, string, error) {
			return SelfUpdate(ctx, targetVersion, nil)
		}
	}
	if cfg.AWGSetup == nil {
		cfg.AWGSetup = defaultSetupAWG
	}
	if cfg.OnRestart == nil {
		cfg.OnRestart = func() { os.Exit(exitCodeRestart) }
	}
	return &Runner{client: client, applier: applier, log: log, cfg: cfg}
}

// Run executes register followed by the continuous reconcile loop until ctx is canceled.
func (r *Runner) Run(ctx context.Context) error {
	adopted := r.cfg.Discover(ctx)
	regResp, err := r.client.Register(ctx, &agentv1.RegisterRequest{
		AgentVersion:   buildinfo.Version,
		SchemaVersions: []string{"1"},
		Capabilities:   agentCapabilities,
		Adopted:        adopted,
	})
	if err != nil {
		return fmt.Errorf("agent register: %w", err)
	}
	interval := r.cfg.PollInterval
	if regResp != nil && regResp.PollInterval() > 0 {
		interval = regResp.PollInterval()
	}
	if r.log != nil {
		r.log.Info("agent registered", "node_id", regResp.NodeID, "poll_sec", int(interval.Seconds()), "adopted", len(adopted))
	}

	r.Step(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			r.Step(ctx)
		}
	}
}

// Step performs a single poll -> reconcile -> report cycle.
func (r *Runner) Step(ctx context.Context) {
	st, newETag, err := r.client.FetchDesiredState(ctx, r.etag)
	rep := &agentv1.Report{
		ReconciledGeneration: r.generation,
		Health:               agentv1.HealthHealthy,
	}

	needRestart := false
	switch {
	case errors.Is(err, agentv1.ErrNotModified):
		// Heartbeat with fresh telemetry/audit only.
	case err != nil:
		if r.log != nil {
			r.log.Warn("poll desired-state failed", "error", err)
		}
		return
	default:
		outcome, applyErr := r.applier.Apply(ctx, st)
		if applyErr != nil {
			rep.Health = agentv1.HealthError
			rep.ProvisioningResults = []agentv1.ProvisioningResult{{
				Generation: st.Generation, OK: false, Detail: applyErr.Error(),
			}}
		} else {
			r.etag = newETag
			r.generation = st.Generation
			rep.ReconciledGeneration = st.Generation
			rep.Containers = outcome.Containers
			rep.ExternalPeers = outcome.ExternalPeers
			detail := outcome.Detail
			if st.SetupAWG != nil {
				if setupDetail, setupErr := r.executeSetupAWG(ctx, st, rep); setupErr == nil && setupDetail != "" {
					detail = appendDetail(detail, setupDetail)
				}
			}
			if st.TargetAgentVersion != "" && r.cfg.SelfUpdater != nil && len(rep.ProvisioningResults) == 0 {
				upgraded, upgDetail, upgErr := r.cfg.SelfUpdater(ctx, st.TargetAgentVersion)
				if upgErr != nil {
					if r.log != nil {
						r.log.Error("agent self-update failed", "target", st.TargetAgentVersion, "error", upgErr)
					}
					rep.Health = agentv1.HealthError
					rep.ProvisioningResults = []agentv1.ProvisioningResult{{
						Generation: st.Generation, OK: false, Detail: "agent self-update: " + upgErr.Error(),
					}}
				} else if upgraded {
					needRestart = true
					detail = appendDetail(detail, upgDetail)
				}
			}
			if len(rep.ProvisioningResults) == 0 {
				rep.ProvisioningResults = []agentv1.ProvisioningResult{{
					Generation: st.Generation, OK: true, Detail: strings.TrimSpace(detail),
				}}
			}
		}
	}

	rep.Traffic, rep.RelayStats = r.cfg.CollectStats(ctx)
	rep.Audit = r.cfg.CollectAudit(ctx)
	if postErr := r.client.PostReport(ctx, rep); postErr != nil && r.log != nil {
		r.log.Warn("post report failed", "error", postErr)
	}
	if needRestart && r.cfg.OnRestart != nil {
		if r.log != nil {
			r.log.Info("agent upgraded, triggering systemd restart", "target", st.TargetAgentVersion)
		}
		r.cfg.OnRestart()
	}
}

func defaultCollectAudit(ctx context.Context) *agentv1.AuditReport {
	sys := audit.InspectSystem(ctx)
	adopted := driver.DiscoverAdopted(ctx)
	insts := make([]agentv1.VPNInstanceAudit, 0, len(adopted))
	for i := range adopted {
		a := &adopted[i]
		ia := agentv1.VPNInstanceAudit{
			Name:       a.Container,
			Runtime:    a.Engine,
			ListenPort: a.ListenPort,
			PeersCount: len(a.Peers),
		}
		if a.Protocol == "xray" {
			ia.Protocol = "xray"
		} else {
			ia.Protocol = audit.DetectAWGMode(a.Interface)
			ia.Errors, ia.Warnings = audit.LintAWGInterface(a.Interface)
		}
		insts = append(insts, ia)
	}
	rep := &agentv1.AuditReport{System: sys, Instances: insts}
	rep.Score = audit.ComputeScore(rep)
	return rep
}

func defaultCollectStats(ctx context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat) {
	adopted := driver.DiscoverAdopted(ctx)
	var samples []agentv1.TrafficSample
	for i := range adopted {
		a := &adopted[i]
		if a.Protocol != "awg" {
			continue
		}
		target := driver.NewTarget(a.Container, "")
		iface := awg.IfaceName(a.ConfigPath)
		if s, err := awg.CollectTraffic(ctx, target, a.Tool, iface); err == nil {
			samples = append(samples, s...)
		}
	}
	return samples, relay.CollectStats(ctx)
}
