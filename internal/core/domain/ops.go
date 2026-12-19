// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"encoding/json"
	"time"
)

// RequestStatus defines the lifecycle of a user-submitted VPN config request.
type RequestStatus string

// Supported VPN request states.
const (
	RequestPending  RequestStatus = "pending"
	RequestApproved RequestStatus = "approved"
	RequestRejected RequestStatus = "rejected"
)

// VPNRequest represents an incoming request for a new VPN configuration.
type VPNRequest struct {
	ID          string        `json:"id"`
	UserID      string        `json:"user_id"`
	NodeID      string        `json:"node_id,omitempty"`
	Protocol    Protocol      `json:"protocol"`
	DeviceType  DeviceType    `json:"device_type"`
	Label       string        `json:"label"`
	Status      RequestStatus `json:"status"`
	Reason      string        `json:"reason,omitempty"`
	PeerID      *string       `json:"peer_id,omitempty"`
	ProcessedBy *string       `json:"processed_by,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// TicketStatus defines the lifecycle of a support ticket.
type TicketStatus string

// Supported support ticket states.
const (
	TicketOpen   TicketStatus = "open"
	TicketClosed TicketStatus = "closed"
)

// Ticket represents a support conversation thread.
type Ticket struct {
	ID        string          `json:"id"`
	UserID    string          `json:"user_id"`
	Category  string          `json:"category"`
	Subject   string          `json:"subject"`
	Status    TicketStatus    `json:"status"`
	Messages  []TicketMessage `json:"messages,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// TicketMessage is a single message within a support ticket thread.
type TicketMessage struct {
	ID        string    `json:"id"`
	TicketID  string    `json:"ticket_id"`
	Sender    string    `json:"sender"` // "user" | "admin"
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// TrafficSnapshot stores a point-in-time aggregate traffic sample for 7d/30d charts.
type TrafficSnapshot struct {
	ID          int64     `json:"id"`
	NodeID      string    `json:"node_id"`
	TotalRx     int64     `json:"total_rx"`
	TotalTx     int64     `json:"total_tx"`
	ActivePeers int       `json:"active_peers"`
	CapturedAt  time.Time `json:"captured_at"`
}

// FleetEvent records edge-triggered node/link/audit state transitions.
type FleetEvent struct {
	ID        int64           `json:"id"`
	NodeID    string          `json:"node_id,omitempty"`
	Severity  string          `json:"severity"` // "info" | "warn" | "crit"
	Kind      string          `json:"kind"`
	Message   string          `json:"message"`
	Details   json.RawMessage `json:"details,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// AuditLog records every privileged administrative action.
type AuditLog struct {
	ID        int64           `json:"id"`
	ActorID   string          `json:"actor_id"`
	Contour   string          `json:"contour"` // "web" | "bot" | "cli" | "plugin"
	Action    string          `json:"action"`
	TargetID  string          `json:"target_id,omitempty"`
	Details   json.RawMessage `json:"details,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// SystemSetting is a key-value runtime setting (sensitive values stored encrypted).
type SystemSetting struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Encrypted bool      `json:"encrypted"`
	UpdatedAt time.Time `json:"updated_at"`
}
