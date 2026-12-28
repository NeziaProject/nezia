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
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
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

var agentCapabilities = []string{"awg-3.1", "xray-multi", "relay-v1", "adopt-v1", "safe-merge", "d47-docker-safe", "ota-self-update", "awg-setup", "ssh-harden", "rebind-cp", "port-acl", "uplinks-v1", "smart-entry-v1"}

// Config configures the pull-only agent loop.
type Config struct {
	PollInterval time.Duration
	Discover     func(ctx context.Context) []agentv1.AdoptedInstance
	CollectAudit func(ctx context.Context) *agentv1.AuditReport
	CollectStats func(ctx context.Context) ([]agentv1.TrafficSample, []agentv1.RelayStat)
	SelfUpdater  func(ctx context.Context, targetVersion string) (upgraded bool, detail string, err error)
	CPUpdater    func(ctx context.Context, targetVersion string) (upgraded, sameBinary bool, detail string, err error)
	AWGSetup     func(ctx context.Context, spec *agentv1.AWGSetupSpec) (detail string, err error)
	HardenSSH    func(ctx context.Context, spec *agentv1.SSHHardenSpec) (detail string, err error)
	RebindCP     func(ctx context.Context, spec *agentv1.RebindCPSpec) (detail string, err error)
	OnRestart    func()
	OnRestartCP  func(ctx context.Context) error
	OnReboot     func(ctx context.Context) error
	Capabilities func() []string
	CPInstanceID func() string
}

// Runner coordinates register, poll, reconcile, and report cycles.
type Runner struct {
	client          Transport
	applier         Applier
	log             *slog.Logger
	cfg             Config
	etag            string
	generation      int64
	lastSetupReqID  string
	lastSSHReqID    string
	lastRebindReqID string
}

// New creates a Runner with sensible production defaults for discovery and audit.
func New(client Transport, applier Applier, log *slog.Logger, cfg *Config) *Runner {
	var c Config
	if cfg != nil {
		c = *cfg
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 30 * time.Second
	}
	if c.Discover == nil {
		c.Discover = driver.DiscoverAdopted
	}
	if c.CollectAudit == nil {
		c.CollectAudit = defaultCollectAudit
	}
	if c.CollectStats == nil {
		c.CollectStats = defaultCollectStats
	}
	if c.SelfUpdater == nil {
		c.SelfUpdater = defaultSelfUpdater
	}
	if c.CPUpdater == nil {
		c.CPUpdater = defaultCPUpdater
	}
	if c.AWGSetup == nil {
		c.AWGSetup = defaultSetupAWG
	}
	if c.HardenSSH == nil {
		c.HardenSSH = defaultHardenSSH
	}
	if c.RebindCP == nil {
		c.RebindCP = defaultRebindCP
	}
	if c.OnRestart == nil {
		c.OnRestart = func() { os.Exit(exitCodeRestart) }
	}
	if c.OnRestartCP == nil {
		c.OnRestartCP = defaultRestartControlPlane
	}
	if c.Capabilities == nil {
		c.Capabilities = defaultCapabilities
	}
	if c.CPInstanceID == nil {
		c.CPInstanceID = defaultCPInstanceID
	}
	return &Runner{client: client, applier: applier, log: log, cfg: c}
}

// Run executes register followed by the continuous reconcile loop until ctx is canceled.
func (r *Runner) Run(ctx context.Context) error {
	if ensureAgentUnitDropIn(ctx) && r.cfg.OnRestart != nil {
		if r.log != nil {
			r.log.Info("agent systemd unit drop-in updated, restarting for full dataplane capabilities")
		}
		r.cfg.OnRestart()
		return nil
	}
	adopted := r.cfg.Discover(ctx)
	regResp, err := r.client.Register(ctx, &agentv1.RegisterRequest{
		AgentVersion:   buildinfo.Version,
		SchemaVersions: []string{"1"},
		Capabilities:   r.cfg.Capabilities(),
		CPInstanceID:   r.cfg.CPInstanceID(),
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
	needCPRestart := false
	needReboot := false
	restartReason := ""
	prevGen := r.generation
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
			rep.Containers = outcome.Containers
			rep.ExternalPeers = outcome.ExternalPeers
			needCPRestart, needRestart, needReboot, restartReason = r.runPostApplyOps(ctx, st, rep, outcome.Detail, prevGen)
			// Only advance ETag and generation after post-apply ops succeed so failed OTA/ops retry cleanly (H-08).
			if rep.Health != agentv1.HealthError && !needReboot {
				r.etag = newETag
				r.generation = st.Generation
				rep.ReconciledGeneration = st.Generation
			} else {
				rep.ReconciledGeneration = prevGen
			}
		}
	}

	rep.Traffic, rep.RelayStats = r.cfg.CollectStats(ctx)
	rep.Audit = r.cfg.CollectAudit(ctx)
	if up, ok := r.applier.(interface{ UplinksSnapshot() *agentv1.UplinksReport }); ok {
		rep.Uplinks = up.UplinksSnapshot()
	}
	if se, ok := r.applier.(interface {
		SmartEntrySnapshot() *agentv1.SmartEntryStatus
	}); ok {
		rep.SmartEntry = se.SmartEntrySnapshot()
	}
	if r.cfg.CPInstanceID != nil {
		rep.CPInstanceID = r.cfg.CPInstanceID()
	}
	if postErr := r.client.PostReport(ctx, rep); postErr != nil && r.log != nil {
		r.log.Warn("post report failed", "error", postErr)
	}
	if needCPRestart && r.cfg.OnRestartCP != nil {
		if r.log != nil {
			r.log.Info("control plane upgraded, restarting nezia.service", "target", st.TargetControlPlaneVersion)
		}
		if err := r.cfg.OnRestartCP(ctx); err != nil && r.log != nil {
			r.log.Error("restart nezia.service failed", "error", err)
		}
	}
	if needRestart && r.cfg.OnRestart != nil {
		if r.log != nil {
			if restartReason == "rebind_cp" {
				r.log.Info("control plane rebind complete, triggering systemd restart")
			} else {
				r.log.Info("agent upgraded, triggering systemd restart", "target", st.TargetAgentVersion)
			}
		}
		r.cfg.OnRestart()
	}
	if needReboot {
		r.triggerHostReboot(ctx)
	}
}
