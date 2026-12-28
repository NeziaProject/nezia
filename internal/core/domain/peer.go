// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// Protocol identifies a VPN protocol managed by Nezia.
type Protocol string

// Supported VPN protocols.
const (
	ProtocolAWG  Protocol = "awg"
	ProtocolXray Protocol = "xray"
)

// PeerStatus tracks the declarative lifecycle of a VPN peer/config.
type PeerStatus string

// Supported peer lifecycle states.
const (
	PeerStatusActive       PeerStatus = "active"
	PeerStatusProvisioning PeerStatus = "provisioning"
	PeerStatusDisabled     PeerStatus = "disabled"
	PeerStatusExpired      PeerStatus = "expired"
)

// PeerOrigin distinguishes Nezia-provisioned peers from Safe-Merge adopted peers.
type PeerOrigin string

// Supported peer provenance values.
const (
	PeerOriginManaged PeerOrigin = "managed"
	PeerOriginAdopted PeerOrigin = "adopted"
)

// DeviceType distinguishes regular client devices, home routers (e.g. Amnis),
// and infrastructure/backbone tunnels (excluded from client traffic totals).
type DeviceType string

// Supported client device profiles.
const (
	DeviceStandard DeviceType = "standard"
	DeviceRouter   DeviceType = "router"
	DeviceInfra    DeviceType = "infra"
)

// Peer represents a single VPN client configuration on a node interface.
type Peer struct {
	ID                string     `json:"id"`
	UserID            string     `json:"user_id"`
	NodeID            string     `json:"node_id"`
	NodeName          string     `json:"node_name,omitempty"`
	InterfaceName     string     `json:"interface_name"`
	Protocol          Protocol   `json:"protocol"`
	ClientID          string     `json:"client_id"`
	Name              string     `json:"name"`
	Status            PeerStatus `json:"status"`
	Origin            PeerOrigin `json:"origin"`
	DeviceType        DeviceType `json:"device_type"`
	PublicKey         string     `json:"public_key,omitempty"`
	PresharedKey      string     `json:"-"`
	AllowedIPs        string     `json:"allowed_ips,omitempty"`
	RoutedCIDRs       string     `json:"routed_cidrs,omitempty"` // Optional LAN CIDRs for Amnis S2S
	VPNURI            string     `json:"-"`
	RawConf           string     `json:"-"`
	PendingGeneration int64      `json:"pending_generation"`
	ProtocolProfile   string     `json:"protocol_profile,omitempty"`
	ParamsHash        string     `json:"params_hash,omitempty"`
	ConfigStale       bool       `json:"config_stale"`
	TrafficRx         int64      `json:"traffic_rx"`
	TrafficTx         int64      `json:"traffic_tx"`
	MonthRx           int64      `json:"month_rx"`
	MonthTx           int64      `json:"month_tx"`
	LastRxCount       int64      `json:"-"`
	LastTxCount       int64      `json:"-"`
	LastHandshakeAt   *time.Time `json:"last_handshake_at,omitempty"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// TrafficTotals aggregates RX/TX bytes (and optional peer count) for a calendar month.
type TrafficTotals struct {
	RxBytes   int64 `json:"rx_bytes"`
	TxBytes   int64 `json:"tx_bytes"`
	PeerCount int   `json:"peer_count,omitempty"`
}

// DeliveryToken represents a revocable /sub/<token> client delivery link.
type DeliveryToken struct {
	ID             string     `json:"id"`
	PeerID         string     `json:"peer_id"`
	TokenHash      string     `json:"-"`
	CreatedBy      string     `json:"created_by"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	AccessCount    int64      `json:"access_count"`
	LastAccessedAt *time.Time `json:"last_accessed_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}
