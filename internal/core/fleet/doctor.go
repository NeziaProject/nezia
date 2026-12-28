// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// DoctorStatus classifies one diagnostic check or aggregate report.
const (
	DoctorPass = "pass"
	DoctorWarn = "warn"
	DoctorFail = "fail"
	DoctorSkip = "skip"
)

// DoctorCheck represents one deterministic check result inside the 6-stage fleet self-test.
type DoctorCheck struct {
	Stage  string `json:"stage"` // heartbeat | firewall | tunnels | uplinks | smart_entry | baseline
	Status string `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// NodeDoctorReport holds the 6-stage health summary for one fleet node.
type NodeDoctorReport struct {
	NodeID       string        `json:"node_id"`
	NodeName     string        `json:"node_name"`
	Role         string        `json:"role"`
	Status       string        `json:"status"`
	AgentVersion string        `json:"agent_version,omitempty"`
	Checks       []DoctorCheck `json:"checks"`
}

// DoctorSummary counts check outcomes across all nodes.
type DoctorSummary struct {
	Pass int `json:"pass"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// DoctorReport is the unified 6-stage zero-SSH fleet diagnostics payload (v1.12 §3).
type DoctorReport struct {
	GeneratedAt string             `json:"generated_at"`
	CPVersion   string             `json:"cp_version"`
	Status      string             `json:"status"`
	Summary     DoctorSummary      `json:"summary"`
	Nodes       []NodeDoctorReport `json:"nodes"`
}

type nodeAuditSnapshot struct {
	Score  string `json:"score"`
	System struct {
		BBREnabled            bool     `json:"bbr_enabled"`
		CVE202698432Protected bool     `json:"cve_2026_98432_protected"`
		SSHPasswordAuthOff    bool     `json:"ssh_password_auth_off"`
		Fail2banActive        bool     `json:"fail2ban_active"`
		AgentUnitLegacy       bool     `json:"agent_unit_legacy,omitempty"`
		RAMTotalMB            int64    `json:"ram_total_mb"`
		RAMPercent            float64  `json:"ram_percent"`
		SwapTotalMB           int64    `json:"swap_total_mb"`
		DiskPercent           float64  `json:"disk_percent"`
		CandidateKernel       string   `json:"candidate_kernel"`
		CriticalIssues        []string `json:"critical_issues"`
		Issues                []string `json:"issues"`
	} `json:"system"`
	Instances []struct {
		Name     string   `json:"name"`
		Protocol string   `json:"protocol"`
		Errors   []string `json:"errors"`
		Warnings []string `json:"warnings"`
	} `json:"instances"`
}

// RunFleetDoctor evaluates all 6 diagnostic stages across every node in the fleet without SSH.
func (s *Service) RunFleetDoctor(ctx context.Context, cpVersion string) (*DoctorReport, error) {
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	now := time.Now().UTC()
	rep := &DoctorReport{
		GeneratedAt: now.Format(time.RFC3339),
		CPVersion:   cpVersion,
		Status:      DoctorPass,
		Nodes:       make([]NodeDoctorReport, 0, len(nodes)),
	}
	for i := range nodes {
		nr := s.evaluateNodeDoctor(ctx, &nodes[i], cpVersion, now)
		for _, ch := range nr.Checks {
			switch ch.Status {
			case DoctorPass:
				rep.Summary.Pass++
			case DoctorWarn:
				rep.Summary.Warn++
			case DoctorFail:
				rep.Summary.Fail++
			}
		}
		rep.Status = worstDoctorStatus(rep.Status, nr.Status)
		rep.Nodes = append(rep.Nodes, nr)
	}
	return rep, nil
}

func (s *Service) evaluateNodeDoctor(ctx context.Context, n *domain.Node, cpVersion string, now time.Time) NodeDoctorReport {
	var aud nodeAuditSnapshot
	hasAudit := len(n.LastAudit) > 0 && json.Unmarshal(n.LastAudit, &aud) == nil
	peers, _, _ := s.Store.ListPeers(ctx, &store.PeerFilter{NodeID: n.ID, Limit: 500})

	checks := []DoctorCheck{
		checkNodeHeartbeat(n, cpVersion, now),
		checkNodeFirewall(hasAudit, &aud),
		checkNodeTunnels(peers, hasAudit, &aud),
		checkNodeUplinks(s.GetUplinksPolicy(ctx, n.ID), s.GetUplinksReport(ctx, n.ID)),
		checkNodeSmartEntry(s.GetSmartEntryPolicy(ctx, n.ID), s.GetSmartEntryStatus(ctx, n.ID)),
		checkNodeBaseline(hasAudit, &aud),
	}
	status := DoctorPass
	for _, ch := range checks {
		status = worstDoctorStatus(status, ch.Status)
	}
	return NodeDoctorReport{
		NodeID:       n.ID,
		NodeName:     n.Name,
		Role:         string(n.Role),
		Status:       status,
		AgentVersion: n.AgentVersion,
		Checks:       checks,
	}
}

func worstDoctorStatus(cur, next string) string {
	rank := func(s string) int {
		switch s {
		case DoctorFail:
			return 3
		case DoctorWarn:
			return 2
		case DoctorPass:
			return 1
		default:
			return 0
		}
	}
	if rank(next) > rank(cur) {
		return next
	}
	return cur
}
