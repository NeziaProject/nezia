// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import "github.com/NeziaProject/nezia/internal/core/domain"

// Report summarizes a completed or dry-run PostgreSQL -> SQLite migration.
type Report struct {
	DryRun       bool         `json:"dry_run"`
	TargetDBPath string       `json:"target_db_path"`
	BackupPath   string       `json:"backup_path,omitempty"`
	Counts       EntityCounts `json:"counts"`
	TotalPeerRx  int64        `json:"total_peer_rx"`
	TotalPeerTx  int64        `json:"total_peer_tx"`
	TotalRelayRx int64        `json:"total_relay_rx"`
	TotalRelayTx int64        `json:"total_relay_tx"`
	Verified     bool         `json:"verified"`
	Warnings     []string     `json:"warnings,omitempty"`
}

// EntityCounts captures migrated record totals per domain entity.
type EntityCounts struct {
	Users            int `json:"users"`
	Admins           int `json:"admins"`
	Nodes            int `json:"nodes"`
	NodeInterfaces   int `json:"node_interfaces"`
	Relays           int `json:"relays"`
	Peers            int `json:"peers"`
	ActivePeers      int `json:"active_peers"`
	DeliveryTokens   int `json:"delivery_tokens"`
	Requests         int `json:"requests"`
	Tickets          int `json:"tickets"`
	TicketMessages   int `json:"ticket_messages"`
	TrafficSnapshots int `json:"traffic_snapshots"`
	AuditLogs        int `json:"audit_logs"`
	Settings         int `json:"settings"`
}

func buildReport(plan *V2Plan, targetPath string, dryRun bool) *Report {
	var peerRx, peerTx, relayRx, relayTx int64
	activePeers := 0
	for i := range plan.Peers {
		peerRx += plan.Peers[i].TrafficRx
		peerTx += plan.Peers[i].TrafficTx
		if plan.Peers[i].Status == domain.PeerStatusActive || plan.Peers[i].Status == domain.PeerStatusProvisioning {
			activePeers++
		}
	}
	for i := range plan.Relays {
		relayRx += plan.Relays[i].RxBytes
		relayTx += plan.Relays[i].TxBytes
	}
	return &Report{
		DryRun:       dryRun,
		TargetDBPath: targetPath,
		Counts: EntityCounts{
			Users:            len(plan.Users),
			Admins:           len(plan.Admins),
			Nodes:            len(plan.Nodes),
			NodeInterfaces:   len(plan.NodeInterfaces),
			Relays:           len(plan.Relays),
			Peers:            len(plan.Peers),
			ActivePeers:      activePeers,
			DeliveryTokens:   len(plan.DeliveryTokens),
			Requests:         len(plan.Requests),
			Tickets:          len(plan.Tickets),
			TicketMessages:   len(plan.TicketMessages),
			TrafficSnapshots: len(plan.TrafficSnapshots),
			AuditLogs:        len(plan.AuditLogs),
			Settings:         len(plan.Settings),
		},
		TotalPeerRx:  peerRx,
		TotalPeerTx:  peerTx,
		TotalRelayRx: relayRx,
		TotalRelayTx: relayTx,
		Warnings:     plan.Warnings,
	}
}
