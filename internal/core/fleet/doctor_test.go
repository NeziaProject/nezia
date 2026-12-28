// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func TestFleetDoctorStages(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	recent := now.Add(-15 * time.Second)

	nOK := &domain.Node{
		Name: "nl-home", Status: domain.NodeStatusActive,
		LastSeenAt: &recent, AgentVersion: "v1.12.0",
		DesiredGeneration: 5, ReportedGeneration: 5,
	}
	if ch := checkNodeHeartbeat(nOK, "v1.12.0", now); ch.Status != DoctorPass {
		t.Fatalf("healthy heartbeat = %+v, want pass", ch)
	}

	nOff := &domain.Node{Name: "ru-entry-1", Status: domain.NodeStatusOffline}
	if ch := checkNodeHeartbeat(nOff, "v1.12.0", now); ch.Status != DoctorFail {
		t.Fatalf("offline heartbeat = %+v, want fail", ch)
	}

	peers := []domain.Peer{
		{Name: "Broken Laptop", Status: domain.PeerStatusActive, TrafficTx: 1024, TrafficRx: 0},
	}
	if ch := checkNodeTunnels(peers, false, nil); ch.Status != DoctorWarn {
		t.Fatalf("one-way peer should warn, got %+v", ch)
	}

	upPol := &UplinksPolicy{Enabled: true, Uplinks: []UplinkSpec{{Name: "awg-nl", Priority: 1}}}
	if ch := checkNodeUplinks(upPol, &UplinksReport{KillSwitchActive: true}); ch.Status != DoctorFail {
		t.Fatalf("active kill-switch must fail, got %+v", ch)
	}

	sePol := &SmartEntryPolicy{Enabled: true}
	if ch := checkNodeSmartEntry(sePol, &SmartEntryStatus{DNSRunning: true, BrainNFTActive: true, VPNDomains: 500, VPNDstLiveCount: 42}); ch.Status != DoctorPass {
		t.Fatalf("healthy smart-entry = %+v, want pass", ch)
	}

	var legacyAud nodeAuditSnapshot
	legacyAud.System.BBREnabled = true
	legacyAud.System.SSHPasswordAuthOff = true
	legacyAud.System.Fail2banActive = true
	legacyAud.System.AgentUnitLegacy = true
	if ch := checkNodeBaseline(true, &legacyAud); ch.Status != DoctorWarn || ch.Hint == "" {
		t.Fatalf("legacy agent unit must emit non-fatal warn + hint, got %+v", ch)
	}
}
