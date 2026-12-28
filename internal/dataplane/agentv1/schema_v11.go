// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package agentv1

import "encoding/json"

// MTLSFirewallPolicy declares the source-IP allowlist enforced on the Control Plane mTLS port (H-03).
type MTLSFirewallPolicy struct {
	Enabled    bool     `json:"enabled"`
	Port       int      `json:"port"`
	AllowedIPs []string `json:"allowed_ips,omitempty"`
}

// PortACL declares a Stealth Source-IP ACL for a single VPN or service port (F-02).
// Ports listed here with non-empty AllowedSources are excluded from the public
// udp/tcp dport allow sets in table inet nezia_input and admitted strictly from AllowedSources.
type PortACL struct {
	Protocol       string   `json:"protocol"` // "udp" | "tcp"
	Port           int      `json:"port"`
	InterfaceName  string   `json:"interface_name,omitempty"`
	AllowedSources []string `json:"allowed_sources"`
}

// RebindCPSpec instructs a remote agent to switch its Control Plane endpoint without SSH (F-03).
// The agent MUST probe NewURL before mutating /etc/nezia/agent.env or /etc/nezia/pki/*,
// report success back to the current Control Plane, and then exit with EX_TEMPFAIL (75).
type RebindCPSpec struct {
	RequestID     string `json:"request_id"`
	NewURL        string `json:"new_url"`
	NewToken      string `json:"new_token,omitempty"`
	CACertPEM     string `json:"ca_cert_pem,omitempty"`
	ClientCertPEM string `json:"client_cert_pem,omitempty"`
	ClientKeyPEM  string `json:"client_key_pem,omitempty"`
}

// UplinkSpec declares one backbone Exit tunnel on a Smart Entry node (F-04).
// Zero-Trust invariant: private keys are generated on-host on the Entry node and NEVER leave it.
type UplinkSpec struct {
	Name           string          `json:"name"`
	ExitNodeID     string          `json:"exit_node_id,omitempty"`
	ExitIfaceName  string          `json:"exit_iface_name,omitempty"`
	Priority       int             `json:"priority"`
	Managed        bool            `json:"managed"`
	Enabled        bool            `json:"enabled"`
	HealthTarget   string          `json:"health_target,omitempty"`
	AssignedIP     string          `json:"assigned_ip,omitempty"`
	ExitEndpoint   string          `json:"exit_endpoint,omitempty"`
	ExitPublicKey  string          `json:"exit_public_key,omitempty"`
	PresharedKey   string          `json:"preshared_key,omitempty"`
	AWGParams      json.RawMessage `json:"awg_params,omitempty"`
	EntryPublicKey string          `json:"entry_public_key,omitempty"`
	ExitPeerID     string          `json:"exit_peer_id,omitempty"`
}

// UplinksPolicy declares Multi-Exit backbone routing (ip rule fwmark 0x10 -> table 100) and failover (F-04).
type UplinksPolicy struct {
	Enabled          bool         `json:"enabled"`
	Mode             string       `json:"mode"` // "auto" | "manual"
	ManualActive     string       `json:"manual_active,omitempty"`
	RoutingTable     int          `json:"routing_table"`      // default 100
	FWMark           string       `json:"fwmark"`             // default "0x10"
	KillSwitch       bool         `json:"kill_switch"`        // blackhole default metric 100
	CheckIntervalSec int          `json:"check_interval_sec"` // default 10
	FailThreshold    int          `json:"fail_threshold"`     // default 3
	RecoverThreshold int          `json:"recover_threshold"`  // default 2
	Uplinks          []UplinkSpec `json:"uplinks,omitempty"`
}

// UplinkStatus captures live health, RTT, and on-host public key for one backbone uplink.
type UplinkStatus struct {
	Name             string `json:"name"`
	ExitNodeID       string `json:"exit_node_id,omitempty"`
	Priority         int    `json:"priority"`
	State            string `json:"state"` // "up" | "down" | "provisioning" | "disabled"
	Active           bool   `json:"active"`
	RTTMs            int    `json:"rtt_ms,omitempty"`
	LastHandshakeSec int64  `json:"last_handshake_sec,omitempty"`
	PublicKey        string `json:"public_key,omitempty"`
	LastError        string `json:"last_error,omitempty"`
}

// UplinksReport is reported by agents running the F-04 backbone watchdog.
type UplinksReport struct {
	Enabled          bool           `json:"enabled"`
	Mode             string         `json:"mode"`
	ActiveUplink     string         `json:"active_uplink,omitempty"`
	KillSwitchActive bool           `json:"kill_switch_active"`
	LastSwitchAt     string         `json:"last_switch_at,omitempty"`
	Failovers24h     int            `json:"failovers_24h,omitempty"`
	Uplinks          []UplinkStatus `json:"uplinks,omitempty"`
}

// ExternalListSpec declares a user-supplied HTTPS ULM list for Mode B Smart Entry (F-05).
type ExternalListSpec struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	RouteID uint32 `json:"route_id"` // 0=bypass, 1=vpn
	Enabled bool   `json:"enabled"`
}

// SmartEntryPolicy declares Mode B Smart Entry routing, embedded Go DNS, and ULM lists (F-05).
type SmartEntryPolicy struct {
	Enabled           bool               `json:"enabled"`
	ClientIfaces      []string           `json:"client_ifaces,omitempty"`
	DNSPort           int                `json:"dns_port,omitempty"` // default 5353
	BlockDoT          bool               `json:"block_dot"`
	BlockVPNAAAA      bool               `json:"block_vpn_aaaa"`
	DirectUpstreams   []string           `json:"direct_upstreams,omitempty"`
	VPNUpstreams      []string           `json:"vpn_upstreams,omitempty"`
	EnabledLists      []string           `json:"enabled_lists,omitempty"`
	ExternalLists     []ExternalListSpec `json:"external_lists,omitempty"`
	CustomVPN         []string           `json:"custom_vpn,omitempty"`
	CustomBypass      []string           `json:"custom_bypass,omitempty"`
	SyncIntervalHours int                `json:"sync_interval_hours,omitempty"`
	SyncNonce         string             `json:"sync_nonce,omitempty"`
}

// DNSQueryEvent captures one recent DNS query processed by the embedded Smart Entry Go DNS proxy.
type DNSQueryEvent struct {
	Time   string   `json:"time"`
	Domain string   `json:"domain"`
	Route  string   `json:"route"` // vpn | bypass | direct
	List   string   `json:"list,omitempty"`
	Source string   `json:"source"` // cache | upstream | stale
	IPs    []string `json:"ips,omitempty"`
	TookMs int      `json:"took_ms"`
}

// SmartEntryStatus captures live DNS, ULM, and table inet brain telemetry from a Smart Entry node.
type SmartEntryStatus struct {
	Enabled         bool            `json:"enabled"`
	DNSRunning      bool            `json:"dns_running"`
	DNSListenAddr   string          `json:"dns_listen_addr,omitempty"`
	BrainNFTActive  bool            `json:"brain_nft_active"`
	QueriesTotal    int64           `json:"queries_total"`
	CacheHitPct     float64         `json:"cache_hit_pct"`
	VPNDomains      int             `json:"vpn_domains"`
	BypassDomains   int             `json:"bypass_domains"`
	VPNCIDRs        int             `json:"vpn_cidrs"`
	BypassCIDRs     int             `json:"bypass_cidrs"`
	VPNDstLiveCount int             `json:"vpn_dst_live_count"`
	LastSyncAt      string          `json:"last_sync_at,omitempty"`
	LastSyncError   string          `json:"last_sync_error,omitempty"`
	ListCounts      map[string]int  `json:"list_counts,omitempty"`
	RecentQueries   []DNSQueryEvent `json:"recent_queries,omitempty"`
}
