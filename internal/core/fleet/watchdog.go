// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
)

const (
	defaultWatchdogInterval = 30 * time.Second
	minOfflineTimeout       = 120 * time.Second
)

// RunWatchdog periodically scans fleet nodes and transitions silent active nodes to offline.
func (s *Service) RunWatchdog(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultWatchdogInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.CheckOfflineNodes(ctx, now.UTC())
		}
	}
}

// CheckOfflineNodes marks active nodes whose last heartbeat exceeded their timeout as offline
// and publishes edge-triggered `node.offline` events. Returns the number of newly offline nodes.
func (s *Service) CheckOfflineNodes(ctx context.Context, now time.Time) int {
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return 0
	}
	marked := 0
	for i := range nodes {
		n := &nodes[i]
		if n.Status != domain.NodeStatusActive || n.LastSeenAt == nil {
			continue
		}
		timeout := offlineTimeoutFor(n)
		silent := now.Sub(*n.LastSeenAt)
		if silent <= timeout {
			continue
		}
		n.Status = domain.NodeStatusOffline
		if err := s.Store.UpdateNodeStatus(ctx, n.ID, domain.NodeStatusOffline); err != nil {
			continue
		}
		msg := fmt.Sprintf("Node %s is offline (no heartbeat for %s)", n.Name, silent.Round(time.Second))
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: n.ID, Severity: severityCrit, Kind: "node_offline", Message: msg,
		})
		s.emit(&plugins.Event{
			Type:     "node.offline",
			NodeID:   n.ID,
			Severity: severityCrit,
			Message:  msg,
		})
		marked++
	}
	return marked
}

func offlineTimeoutFor(n *domain.Node) time.Duration {
	poll := 30 * time.Second
	if n.PollIntervalSec > 0 {
		poll = time.Duration(n.PollIntervalSec) * time.Second
	}
	return max(3*poll+30*time.Second, minOfflineTimeout)
}

func (s *Service) trackHealthTransition(ctx context.Context, node *domain.Node, health, provSummary string) {
	s.stateMu.Lock()
	if s.errNodes == nil {
		s.errNodes = make(map[string]bool)
	}
	wasErr := s.errNodes[node.ID]
	if health == "error" {
		s.errNodes[node.ID] = true
		s.stateMu.Unlock()
		if !wasErr {
			msg := fmt.Sprintf("Node %s reported reconcile error", node.Name)
			if strings.TrimSpace(provSummary) != "" {
				msg += ": " + strings.TrimSpace(provSummary)
			}
			s.emit(&plugins.Event{
				Type:     "node.reconcile_error",
				NodeID:   node.ID,
				Severity: severityCrit,
				Message:  msg,
			})
		}
		return
	}
	if wasErr {
		delete(s.errNodes, node.ID)
		s.stateMu.Unlock()
		msg := fmt.Sprintf("Node %s reconcile recovered (rev %d)", node.Name, node.ReportedGeneration)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: severityInfo, Kind: "node_reconcile_recovered", Message: msg,
		})
		s.emit(&plugins.Event{
			Type:     "node.reconcile_recovered",
			NodeID:   node.ID,
			Severity: severityInfo,
			Message:  msg,
		})
		return
	}
	s.stateMu.Unlock()
}

func (s *Service) trackAuditScoreTransition(node *domain.Node, rawAudit json.RawMessage) {
	if len(rawAudit) == 0 {
		return
	}
	var hdr struct {
		Score string `json:"score"`
	}
	if err := json.Unmarshal(rawAudit, &hdr); err != nil {
		return
	}
	score := strings.ToLower(strings.TrimSpace(hdr.Score))
	if score == "" {
		return
	}
	s.stateMu.Lock()
	if s.auditScores == nil {
		s.auditScores = make(map[string]string)
	}
	prev := s.auditScores[node.ID]
	s.auditScores[node.ID] = score
	s.stateMu.Unlock()

	if prev == "" || prev == score {
		return
	}
	if score == "warning" || score == "critical" {
		sev := "warn"
		if score == "critical" {
			sev = "crit"
		}
		s.emit(&plugins.Event{
			Type:     "node.audit_warn",
			NodeID:   node.ID,
			Severity: sev,
			Message:  fmt.Sprintf("Node %s security audit degraded: %s -> %s", node.Name, prev, score),
		})
	}
}

const trafficSnapshotInterval = 15 * time.Minute

func (s *Service) shouldSnapshot(nodeID string, now time.Time) bool {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	if s.lastSnap == nil {
		s.lastSnap = make(map[string]time.Time)
	}
	prev, ok := s.lastSnap[nodeID]
	if ok && now.Sub(prev) < trafficSnapshotInterval && prev.UTC().Day() == now.UTC().Day() {
		return false
	}
	s.lastSnap[nodeID] = now
	return true
}
