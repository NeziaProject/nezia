// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"encoding/json"
	"time"
)

// NodeRole defines the topological role of a VPN or transit host.
type NodeRole string

// Supported fleet node roles.
const (
	NodeRoleStandalone NodeRole = "standalone"
	NodeRoleEntry      NodeRole = "entry"
	NodeRoleExit       NodeRole = "exit"
	NodeRoleRelay      NodeRole = "relay"
)

// NodeStatus defines the administrative lifecycle state of a node.
type NodeStatus string

// Supported administrative node states.
const (
	NodeStatusActive   NodeStatus = "active"
	NodeStatusDraining NodeStatus = "draining"
	NodeStatusOffline  NodeStatus = "offline"
)

// DataplaneEngine describes which VPN engine manages the host dataplane.
type DataplaneEngine string

// Supported dataplane execution engines.
const (
	EngineAuto      DataplaneEngine = "auto"
	EngineKernel    DataplaneEngine = "kernel"
	EngineUserspace DataplaneEngine = "userspace"
	EngineDocker    DataplaneEngine = "docker"
)

// Node represents a fleet VPN or relay server managed pull-only via /agent/v1.
// Server private keys are NEVER stored in Node or SQLite (ADR-0005/0011).
type Node struct {
	ID                 string          `json:"id"`
	OwnerID            string          `json:"owner_id,omitempty"` // Reserved multi-tenant SaaS seam (ADR-0006)
	Name               string          `json:"name"`
	Role               NodeRole        `json:"role"`
	Status             NodeStatus      `json:"status"`
	Engine             DataplaneEngine `json:"engine"`
	SafeMerge          bool            `json:"safe_merge"`
	Endpoint           string          `json:"endpoint"`
	AgentTokenHash     string          `json:"-"`
	AgentVersion       string          `json:"agent_version"`
	PollIntervalSec    int             `json:"poll_interval_sec"`
	DesiredGeneration  int64           `json:"desired_generation"`
	ReportedGeneration int64           `json:"reported_generation"`
	HardeningProfile   string          `json:"hardening_profile"`
	AWGServerConfig    json.RawMessage `json:"awg_server_config,omitempty"`
	AWGClientParams    json.RawMessage `json:"awg_client_params,omitempty"`
	XrayServerConfig   json.RawMessage `json:"xray_server_config,omitempty"`
	LastAudit          json.RawMessage `json:"last_audit,omitempty"`
	Telemetry          json.RawMessage `json:"telemetry,omitempty"`
	LastSeenAt         *time.Time      `json:"last_seen_at,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// NodeInterface models a single VPN interface or adopted container on a multi-interface node.
type NodeInterface struct {
	ID             string          `json:"id"`
	NodeID         string          `json:"node_id"`
	Name           string          `json:"name"`
	Protocol       Protocol        `json:"protocol"`
	Engine         DataplaneEngine `json:"engine"`
	ContainerName  string          `json:"container_name,omitempty"`
	ConfigPath     string          `json:"config_path"`
	ListenPort     int             `json:"listen_port"`
	SubnetPrefix   string          `json:"subnet_prefix"`
	ServerPubKey   string          `json:"server_public_key"`
	ClientParams   json.RawMessage `json:"client_params,omitempty"`
	AllowedSources []string        `json:"allowed_sources,omitempty"`
	Adopted        bool            `json:"adopted"`
	IsPrimary      bool            `json:"is_primary"`
	RxBytes        int64           `json:"rx_bytes"`
	TxBytes        int64           `json:"tx_bytes"`
	PeerCount      int             `json:"peer_count"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// RelayProtocol defines the L4 transport forwarded by a Mode A relay.
type RelayProtocol string

// Supported Mode A relay transport protocols.
const (
	RelayProtoUDP RelayProtocol = "udp"
	RelayProtoTCP RelayProtocol = "tcp"
)

// RelayForward models an N:M L4 transit forward rule (ADR-0010).
type RelayForward struct {
	ID           string        `json:"id"`
	RelayNodeID  *string       `json:"relay_node_id,omitempty"`
	TargetNodeID string        `json:"target_node_id"`
	Protocol     RelayProtocol `json:"protocol"`
	ListenHost   string        `json:"listen_host"`
	ListenPort   int           `json:"listen_port"`
	TargetPort   int           `json:"target_port"`
	Region       string        `json:"region"`
	Label        string        `json:"label"`
	IsDefault    bool          `json:"is_default"`
	Enabled      bool          `json:"enabled"`
	RxBytes      int64         `json:"rx_bytes"`
	TxBytes      int64         `json:"tx_bytes"`
	LastRxBytes  int64         `json:"-"`
	LastTxBytes  int64         `json:"-"`
	Packets      int64         `json:"packets"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}
