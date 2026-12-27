// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type uplinkState struct {
	healthy       bool
	failStreak    int
	okStreak      int
	rttMs         int
	lastHandshake int64
	publicKey     string
	configErr     string
	lastErr       string
	initialized   bool
}

// Watchdog runs the F-04 Multi-Exit health-check loop with hysteresis failover and kill-switch support.
type Watchdog struct {
	mgr    *Manager
	prober Prober
	log    *slog.Logger

	mu          sync.RWMutex
	policy      *agentv1.UplinksPolicy
	states      map[string]*uplinkState
	active      string
	lastSwitch  time.Time
	switchTimes []time.Time
	cancelLoop  context.CancelFunc
}

// NewWatchdog constructs a Multi-Exit failover watchdog.
func NewWatchdog(mgr *Manager, prober Prober, log *slog.Logger) *Watchdog {
	if mgr == nil {
		mgr = NewManager(log)
	}
	if prober == nil {
		prober = &HostProber{Runner: mgr.Runner}
	}
	return &Watchdog{
		mgr:    mgr,
		prober: prober,
		log:    log,
		states: make(map[string]*uplinkState),
	}
}

// Apply reconciles interfaces, policy routing, and restarts the background probe ticker when enabled.
func (w *Watchdog) Apply(ctx context.Context, pol *agentv1.UplinksPolicy) error {
	if pol == nil || !pol.Enabled {
		w.Stop()
		if pol != nil {
			_ = w.mgr.EnsurePolicyRouting(ctx, pol)
		}
		w.mu.Lock()
		w.policy = pol
		w.active = ""
		w.mu.Unlock()
		return nil
	}

	pubKeys, configErrs, err := w.mgr.EnsureInterfaces(ctx, pol)
	if err != nil {
		return err
	}
	if rtErr := w.mgr.EnsurePolicyRouting(ctx, pol); rtErr != nil {
		return rtErr
	}

	w.mu.Lock()
	w.policy = pol
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		st := w.states[u.Name]
		if st == nil {
			st = &uplinkState{}
			w.states[u.Name] = st
		}
		if pk := pubKeys[u.Name]; pk != "" {
			st.publicKey = pk
		}
		st.configErr = configErrs[u.Name]
		if st.configErr != "" {
			st.lastErr = st.configErr
		}
	}
	if w.cancelLoop != nil {
		w.cancelLoop()
	}
	loopCtx, cancel := context.WithCancel(context.Background())
	w.cancelLoop = cancel
	w.mu.Unlock()

	// Run one immediate evaluation pass so active route and report are populated promptly.
	w.CheckOnce(ctx)
	go w.loop(loopCtx)
	return nil
}

// Stop halts the background probe loop.
func (w *Watchdog) Stop() {
	w.mu.Lock()
	cancel := w.cancelLoop
	w.cancelLoop = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *Watchdog) loop(ctx context.Context) {
	for {
		interval := 10 * time.Second
		w.mu.RLock()
		if w.policy != nil && w.policy.CheckIntervalSec >= 3 {
			interval = time.Duration(w.policy.CheckIntervalSec) * time.Second
		}
		w.mu.RUnlock()

		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
			w.CheckOnce(ctx)
		}
	}
}

// CheckOnce probes every enabled uplink once, applies hysteresis thresholds, and updates table 100.
func (w *Watchdog) CheckOnce(ctx context.Context) {
	w.mu.RLock()
	pol := w.policy
	w.mu.RUnlock()
	if pol == nil || !pol.Enabled {
		return
	}

	failThr := max(pol.FailThreshold, 1)
	recThr := max(pol.RecoverThreshold, 1)

	results := make(map[string]ProbeResult, len(pol.Uplinks))
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		if !u.Enabled {
			continue
		}
		results[u.Name] = w.prober.Probe(ctx, u.Name, u.HealthTarget)
	}

	w.mu.Lock()
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		st := w.states[u.Name]
		if st == nil {
			st = &uplinkState{}
			w.states[u.Name] = st
		}
		if !u.Enabled {
			st.healthy = false
			st.failStreak = 0
			st.okStreak = 0
			continue
		}
		res := results[u.Name]
		st.rttMs, st.lastHandshake, st.lastErr = res.RTTMs, res.LastHandshakeSec, res.Err
		if st.configErr != "" {
			st.lastErr = st.configErr
		}
		if !st.initialized {
			st.initialized = true
			st.healthy = res.OK
			if res.OK {
				st.okStreak = recThr
			} else {
				st.failStreak = failThr
			}
			continue
		}
		if res.OK {
			st.failStreak = 0
			st.okStreak++
			if !st.healthy && st.okStreak >= recThr {
				st.healthy = true
			}
		} else {
			st.okStreak = 0
			st.failStreak++
			if st.healthy && st.failStreak >= failThr {
				st.healthy = false
			}
		}
	}

	nextActive := w.selectActiveLocked(pol)
	prevActive := w.active
	changed := nextActive != prevActive
	if changed {
		now := time.Now().UTC()
		w.active = nextActive
		w.lastSwitch = now
		w.switchTimes = append(w.switchTimes, now)
	}
	table := pol.RoutingTable
	w.mu.Unlock()

	if changed || nextActive == "" {
		if err := w.mgr.SwitchActive(ctx, table, nextActive); err != nil && w.log != nil {
			w.log.Warn("uplink route switch failed", "active", nextActive, "error", err)
		} else if changed && w.log != nil {
			w.log.Info("backbone uplink switched", "from", prevActive, "to", nextActive)
		}
	}
}

func (w *Watchdog) selectActiveLocked(pol *agentv1.UplinksPolicy) string {
	if pol.Mode == "manual" && pol.ManualActive != "" {
		for i := range pol.Uplinks {
			u := &pol.Uplinks[i]
			if u.Name == pol.ManualActive && u.Enabled {
				if st := w.states[u.Name]; st != nil && st.healthy {
					return u.Name
				}
			}
		}
		return ""
	}
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		if !u.Enabled {
			continue
		}
		if st := w.states[u.Name]; st != nil && st.healthy {
			return u.Name
		}
	}
	return ""
}
