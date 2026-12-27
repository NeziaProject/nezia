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
	"github.com/NeziaProject/nezia/internal/core/store"
)

type provisioningResultInput struct {
	Generation int64  `json:"generation"`
	OK         bool   `json:"ok"`
	Detail     string `json:"detail,omitempty"`
}

type relayStatInput struct {
	RelayID    int64 `json:"relay_id"`
	BytesIn    int64 `json:"bytes_in"`
	BytesOut   int64 `json:"bytes_out"`
	PacketsIn  int64 `json:"packets_in"`
	PacketsOut int64 `json:"packets_out"`
}

// HandleReport ingests reconcile state, monotonic traffic deltas, relay stats, Safe-Merge peers, and audits.
func (s *Service) HandleReport(ctx context.Context, node *domain.Node, rep *ReportInput) error {
	now := time.Now().UTC()
	wasOffline := node.Status == domain.NodeStatusOffline
	node.LastSeenAt = &now
	if rep.ReconciledGeneration > node.ReportedGeneration {
		node.ReportedGeneration = rep.ReconciledGeneration
	}
	if len(rep.Audit) > 0 {
		node.LastAudit = rep.Audit
	}
	if wasOffline {
		node.Status = domain.NodeStatusActive
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: severityInfo, Kind: "node_online",
			Message: fmt.Sprintf("Node %s recovered online", node.Name),
		})
		s.emit(&plugins.Event{
			Type:     "node.online",
			NodeID:   node.ID,
			Severity: severityInfo,
			Message:  fmt.Sprintf("Node %s recovered online", node.Name),
		})
	}
	if err := s.Store.UpdateNode(ctx, node); err != nil {
		return err
	}
	s.syncCPOTAFromReport(ctx, node, rep.CPInstanceID)

	totalRx, totalTx, activePeers := s.ingestPeerTraffic(ctx, node, rep.Traffic, now)
	s.activateProvisionedPeers(ctx, node)
	s.ingestRelayStats(ctx, node, rep.RelayStats)
	provSummary := s.ingestProvisioningResults(ctx, node, rep.ProvisioningResults)
	s.clearFinishedAWGSetup(ctx, node)
	s.clearFinishedSSHHarden(ctx, node, false)
	s.clearFinishedRebindCP(ctx, node, false)
	s.ingestUplinksReport(ctx, node, rep.Uplinks)
	s.ingestSmartEntryReport(ctx, node, rep.SmartEntry)
	s.trackHealthTransition(ctx, node, rep.Health, provSummary)
	s.trackAuditScoreTransition(node, rep.Audit)

	// Safe-Merge: import any externally discovered peers without deleting them.
	if len(rep.ExternalPeers) > 0 {
		if ownerID, err := s.ensureDefaultOwner(ctx); err == nil {
			_, _ = s.importPeers(ctx, node.ID, ownerID, rep.ExternalPeers)
		}
	}

	if len(rep.Traffic) > 0 && s.shouldSnapshot(node.ID, now) {
		_ = s.Store.InsertTrafficSnapshot(ctx, &domain.TrafficSnapshot{
			NodeID: node.ID, TotalRx: totalRx, TotalTx: totalTx,
			ActivePeers: activePeers, CapturedAt: now,
		})
	}

	msg := fmt.Sprintf("node %s gen=%d health=%s", node.Name, node.ReportedGeneration, rep.Health)
	if provSummary != "" {
		msg += " | " + provSummary
	}
	s.emit(&plugins.Event{
		Type:    "node.report",
		NodeID:  node.ID,
		Message: msg,
	})
	return nil
}

func (s *Service) ingestProvisioningResults(ctx context.Context, node *domain.Node, raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var results []provisioningResultInput
	if err := json.Unmarshal(raw, &results); err != nil || len(results) == 0 {
		return ""
	}
	lastSummary := ""
	for _, r := range results {
		detail := strings.TrimSpace(r.Detail)
		if !r.OK {
			if detail == "" {
				detail = "reconcile failed"
			}
			lastSummary = "error: " + detail
			if strings.HasPrefix(detail, "agent self-update:") {
				s.recordAgentUpgradeFailure(ctx, node, detail)
			}
			if strings.HasPrefix(detail, "cp self-update:") {
				s.recordCPUpgradeFailure(ctx, detail)
			}
			if strings.HasPrefix(detail, "ssh-harden:") {
				s.clearFinishedSSHHarden(ctx, node, true)
			}
			if strings.HasPrefix(detail, "rebind-cp:") {
				s.clearFinishedRebindCP(ctx, node, true)
			}
			if strings.HasPrefix(detail, "awg setup ") {
				s.recordAWGSetupFailure(ctx, node, detail)
			}
			_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
				NodeID: node.ID, Severity: severityCrit, Kind: "node_reconcile_error",
				Message: fmt.Sprintf("Node %s rev %d failed: %s", node.Name, r.Generation, detail),
			})
			continue
		}
		if detail != "" {
			lastSummary = detail
			_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
				NodeID: node.ID, Severity: severityInfo, Kind: "node_reconcile",
				Message: fmt.Sprintf("Node %s rev %d applied: %s", node.Name, r.Generation, detail),
			})
		}
	}
	return lastSummary
}

func (s *Service) ingestPeerTraffic(ctx context.Context, node *domain.Node, samples []TrafficInput, now time.Time) (totalRx, totalTx int64, activePeers int) {
	month := now.UTC().Format("2006-01")
	for _, sample := range samples {
		if sample.LastHandshake > 0 {
			activePeers++
		}
		p, err := s.Store.GetPeerByNodeClientID(ctx, node.ID, sample.ClientID)
		if err != nil {
			continue
		}
		dRx := monotonicDelta(sample.RX, p.LastRxCount)
		dTx := monotonicDelta(sample.TX, p.LastTxCount)
		p.TrafficRx += dRx
		p.TrafficTx += dTx
		p.LastRxCount = max(sample.RX, 0)
		p.LastTxCount = max(sample.TX, 0)
		totalRx += p.TrafficRx
		totalTx += p.TrafficTx
		if sample.LastHandshake > 0 {
			hs := time.Unix(sample.LastHandshake, 0).UTC()
			p.LastHandshakeAt = &hs
		}
		if p.Status == domain.PeerStatusProvisioning && node.ReportedGeneration >= p.PendingGeneration {
			p.Status = domain.PeerStatusActive
		}
		_ = s.Store.UpdatePeer(ctx, p)
		if dRx > 0 || dTx > 0 {
			_ = s.Store.AddPeerMonthlyTraffic(ctx, p.ID, month, dRx, dTx)
		}
	}
	return totalRx, totalTx, activePeers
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

func (s *Service) activateProvisionedPeers(ctx context.Context, node *domain.Node) {
	peers, _, err := s.Store.ListPeers(ctx, &store.PeerFilter{
		NodeID: node.ID,
		Status: domain.PeerStatusProvisioning,
		Limit:  500,
	})
	if err != nil {
		return
	}
	for i := range peers {
		p := &peers[i]
		if node.ReportedGeneration >= p.PendingGeneration {
			p.Status = domain.PeerStatusActive
			_ = s.Store.UpdatePeer(ctx, p)
		}
	}
}

func (s *Service) ingestRelayStats(ctx context.Context, node *domain.Node, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var stats []relayStatInput
	if err := json.Unmarshal(raw, &stats); err != nil || len(stats) == 0 {
		return
	}
	all, err := s.Store.ListRelays(ctx, "")
	if err != nil {
		return
	}
	ownedByIndex := make(map[int64]*domain.RelayForward)
	var idx int64
	for i := range all {
		r := &all[i]
		if !r.Enabled || r.RelayNodeID == nil || *r.RelayNodeID != node.ID {
			continue
		}
		idx++
		ownedByIndex[idx] = r
	}
	for _, st := range stats {
		fwd, ok := ownedByIndex[st.RelayID]
		if !ok {
			continue // anti-IDOR: ignore unowned relay IDs
		}
		fwd.RxBytes += monotonicDelta(st.BytesIn, fwd.LastRxBytes)
		fwd.TxBytes += monotonicDelta(st.BytesOut, fwd.LastTxBytes)
		fwd.LastRxBytes = max(st.BytesIn, 0)
		fwd.LastTxBytes = max(st.BytesOut, 0)
		if st.PacketsIn >= 0 && st.PacketsOut >= 0 {
			fwd.Packets = st.PacketsIn + st.PacketsOut
		}
		_ = s.Store.UpdateRelay(ctx, fwd)
	}
}
