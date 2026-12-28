// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package agentv1 implements the pull-only /agent/v1 wire protocol (ADR-0005).
package agentv1

import "encoding/json"

// Supported reported agent health states (ADR-0005).
const (
	HealthHealthy  = "healthy"
	HealthDegraded = "degraded"
	HealthError    = "error"
)

// Supported declarative node lifecycle states.
const (
	StateActive   = "active"
	StateDraining = "draining"
)

// Peer is one WireGuard/AmneziaWG peer to reconcile.
type Peer struct {
	PublicKey           string `json:"public_key"`
	AllowedIPs          string `json:"allowed_ips"`
	PresharedKey        string `json:"preshared_key,omitempty"`
	Endpoint            string `json:"endpoint,omitempty"`
	PersistentKeepalive string `json:"persistent_keepalive,omitempty"`
}

// XrayClient is one Xray client entry (backward-compatible with v1 VLESS and multi-protocol v2).
type XrayClient struct {
	ID         string `json:"id,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	InboundTag string `json:"inbound_tag,omitempty"`
	Flow       string `json:"flow,omitempty"`
	Password   string `json:"password,omitempty"`
	Method     string `json:"method,omitempty"`
	Email      string `json:"email,omitempty"`
}

// ContainerSpec is one managed VPN instance (host kernel, userspace, or Docker container).
type ContainerSpec struct {
	Name         string          `json:"name"`
	Protocol     string          `json:"protocol"` // awg | xray
	Engine       string          `json:"engine,omitempty"`
	Image        string          `json:"image,omitempty"`
	SafeMerge    bool            `json:"safe_merge,omitempty"`
	ServerConfig json.RawMessage `json:"server_config,omitempty"`
	Peers        []Peer          `json:"peers,omitempty"`
	Clients      []XrayClient    `json:"clients,omitempty"`
}

// RelayRule is one declarative Mode A L4 nftables forwarding rule (ADR-0010).
type RelayRule struct {
	ID         int64  `json:"id"`
	RuleUID    string `json:"rule_uid,omitempty"`
	Protocol   string `json:"protocol"` // udp | tcp
	ListenPort int    `json:"listen_port"`
	TargetHost string `json:"target_host"`
	TargetPort int    `json:"target_port"`
}

// AWGSetupSpec carries declarative operator-approved AWG 3.1+ Mode A parameters.
// The agent builds the setup script locally via vpn.BuildAWG31Plan instead of executing raw scripts (C-01).
type AWGSetupSpec struct {
	RequestID              string `json:"request_id"`
	Mode                   string `json:"mode"`
	Engine                 string `json:"engine,omitempty"`
	UpgradeKernelAndReboot bool   `json:"upgrade_kernel_and_reboot,omitempty"`
	InterfaceName          string `json:"interface_name"`
	ListenPort             int    `json:"listen_port"`
	SubnetPrefix           string `json:"subnet_prefix"`
	I1                     string `json:"i1,omitempty"`
	Script                 string `json:"script,omitempty"`
}

// SSHHardenSpec carries an operator-approved Zero-SSH OpenSSH hardening task
// executed pull-only by nezia-agent with fail-closed `sshd -t` validation.
type SSHHardenSpec struct {
	RequestID           string `json:"request_id"`
	DisablePasswordAuth bool   `json:"disable_password_auth"`
	SSHPort             int    `json:"ssh_port,omitempty"`
	AuthorizedKey       string `json:"authorized_key,omitempty"`
}

// MeshRule allows L3 forwarding between two interfaces (optionally scoped to CIDRs).
type MeshRule struct {
	FromIface string   `json:"from_iface"`
	ToIface   string   `json:"to_iface"`
	DestCIDRs []string `json:"dest_cidrs,omitempty"`
}

// MeshPolicy declares native Roam P2P, Home LAN bridge, and MSS clamping rules.
type MeshPolicy struct {
	MSSClamping bool       `json:"mss_clamping"`
	P2PIfaces   []string   `json:"p2p_ifaces,omitempty"`
	Bridges     []MeshRule `json:"bridges,omitempty"`
}

// DesiredState is the declarative target state pulled by the agent.
type DesiredState struct {
	SchemaVersion             string              `json:"schema_version"`
	NodeID                    string              `json:"node_id"`
	Generation                int64               `json:"generation"`
	HardeningProfile          string              `json:"hardening_profile,omitempty"`
	PublicDomain              string              `json:"public_domain,omitempty"`
	TargetAgentVersion        string              `json:"target_agent_version,omitempty"`
	TargetControlPlaneVersion string              `json:"target_cp_version,omitempty"`
	SetupAWG                  *AWGSetupSpec       `json:"setup_awg,omitempty"`
	HardenSSH                 *SSHHardenSpec      `json:"harden_ssh,omitempty"`
	MeshPolicy                *MeshPolicy         `json:"mesh_policy,omitempty"`
	MTLSFirewall              *MTLSFirewallPolicy `json:"mtls_firewall,omitempty"`
	PortACLs                  []PortACL           `json:"port_acls,omitempty"`
	UntrustedVPNIfaces        []string            `json:"untrusted_vpn_ifaces,omitempty"`
	RebindCP                  *RebindCPSpec       `json:"rebind_cp,omitempty"`
	Uplinks                   *UplinksPolicy      `json:"uplinks,omitempty"`
	SmartEntry                *SmartEntryPolicy   `json:"smart_entry,omitempty"`
	SafeMerge                 bool                `json:"safe_merge,omitempty"`
	Containers                []ContainerSpec     `json:"containers"`
	Relays                    []RelayRule         `json:"relays"`
	Routes                    json.RawMessage     `json:"routes,omitempty"`
	State                     string              `json:"state"`
}

// ContainerStatus is one VPN instance's observed status in a report.
type ContainerStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// ProvisioningResult reports the outcome of applying one desired-state generation.
type ProvisioningResult struct {
	Generation int64  `json:"generation"`
	OK         bool   `json:"ok"`
	Detail     string `json:"detail,omitempty"`
}

// TrafficSample is per-client traffic counters (bytes) and latest handshake unix timestamp.
type TrafficSample struct {
	ClientID      string `json:"client_id"`
	Interface     string `json:"interface,omitempty"`
	RX            int64  `json:"rx"`
	TX            int64  `json:"tx"`
	LastHandshake int64  `json:"last_handshake,omitempty"`
}

// SystemAudit captures host security baseline (D-47) and resource telemetry.
type SystemAudit struct {
	KernelVersion          string   `json:"kernel_version"`
	RunningKernel          string   `json:"running_kernel,omitempty"`
	CandidateKernel        string   `json:"candidate_kernel,omitempty"`
	KernelHeadersAvailable *bool    `json:"kernel_headers_available,omitempty"`
	AWGKmodLoaded          bool     `json:"awg_kmod_loaded"`
	AWGKmodVersion         string   `json:"awg_kmod_version,omitempty"`
	BBREnabled             bool     `json:"bbr_enabled"`
	CVE202698432Protected  bool     `json:"cve_2026_98432_protected"`
	SSHPort                int      `json:"ssh_port,omitempty"`
	SSHPasswordAuthOff     bool     `json:"ssh_password_auth_off"`
	SSHAuthorizedKeysCount int      `json:"ssh_authorized_keys_count,omitempty"`
	Fail2banActive         bool     `json:"fail2ban_active"`
	AgentUnitLegacy        bool     `json:"agent_unit_legacy,omitempty"`
	SwapTotalMB            int64    `json:"swap_total_mb"`
	DpkgClean              bool     `json:"dpkg_clean"`
	DockerPresent          bool     `json:"docker_present,omitempty"`
	CPUPercent             float64  `json:"cpu_percent,omitempty"`
	LoadAvg1               float64  `json:"load_avg_1,omitempty"`
	RAMUsedMB              int64    `json:"ram_used_mb,omitempty"`
	RAMTotalMB             int64    `json:"ram_total_mb,omitempty"`
	RAMPercent             float64  `json:"ram_percent,omitempty"`
	DiskFreeGB             float64  `json:"disk_free_gb,omitempty"`
	DiskTotalGB            float64  `json:"disk_total_gb,omitempty"`
	DiskPercent            float64  `json:"disk_percent,omitempty"`
	UptimeSec              int64    `json:"uptime_sec,omitempty"`
	CriticalIssues         []string `json:"critical_issues,omitempty"`
	Issues                 []string `json:"issues,omitempty"`
}

// VPNInstanceAudit captures D-50 protocol linting and aggregate counters for one VPN instance.
type VPNInstanceAudit struct {
	Name          string   `json:"name"`
	Runtime       string   `json:"runtime"`  // host-kernel | host-userspace | docker
	Protocol      string   `json:"protocol"` // 3.1-mode-a | 3.1-mode-b | 2.0 | 1.5 | 1.0 | xray
	ListenPort    int      `json:"listen_port,omitempty"`
	PeersCount    int      `json:"peers_count"`
	OnlinePeers   int      `json:"online_peers,omitempty"`
	RXBytes       int64    `json:"rx_bytes,omitempty"`
	TXBytes       int64    `json:"tx_bytes,omitempty"`
	LastHandshake int64    `json:"last_handshake,omitempty"`
	Errors        []string `json:"errors,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`
}

// AuditReport is the combined host + protocol scorecard.
type AuditReport struct {
	Score     string             `json:"score"` // optimal | warning | critical
	System    SystemAudit        `json:"system"`
	Instances []VPNInstanceAudit `json:"instances,omitempty"`
}

// RelayStat captures cumulative nftables counters for one relay rule.
type RelayStat struct {
	RelayID    int64 `json:"relay_id"`
	BytesIn    int64 `json:"bytes_in"`
	BytesOut   int64 `json:"bytes_out"`
	PacketsIn  int64 `json:"packets_in"`
	PacketsOut int64 `json:"packets_out"`
}

// AdoptedPeer represents an existing or externally-added peer discovered on the node.
type AdoptedPeer struct {
	PublicKey    string `json:"public_key"`
	AllowedIPs   string `json:"allowed_ips"`
	PresharedKey string `json:"preshared_key,omitempty"`
	ClientName   string `json:"client_name,omitempty"`
	Protocol     string `json:"protocol,omitempty"`
	Interface    string `json:"interface,omitempty"`
}

// AdoptedInstance represents an existing AWG or Xray instance discovered for Nezia Lite adopt.
type AdoptedInstance struct {
	Container    string            `json:"container"` // "host" | "amnezia-awg2" | "amnezia-awg3" | "amnezia-xray"
	Protocol     string            `json:"protocol,omitempty"`
	Engine       string            `json:"engine,omitempty"`
	ConfigPath   string            `json:"config_path"`
	Tool         string            `json:"tool"`    // "awg" | "wg" | "xray"
	Version      string            `json:"version"` // "3.1" | "2.0" | "1.5" | "xray"
	ListenPort   int               `json:"listen_port"`
	ServerPubKey string            `json:"server_public_key,omitempty"`
	SubnetPrefix string            `json:"subnet_prefix,omitempty"`
	Interface    map[string]string `json:"interface,omitempty"`
	Peers        []AdoptedPeer     `json:"peers,omitempty"`
}

// Report is posted by the agent after a reconcile pass or 304 heartbeat.
type Report struct {
	ReconciledGeneration int64                `json:"reconciled_generation"`
	Health               string               `json:"health"`
	CPInstanceID         string               `json:"cp_instance_id,omitempty"`
	Containers           []ContainerStatus    `json:"containers,omitempty"`
	ProvisioningResults  []ProvisioningResult `json:"provisioning_results,omitempty"`
	Traffic              []TrafficSample      `json:"traffic,omitempty"`
	RelayStats           []RelayStat          `json:"relay_stats,omitempty"`
	ExternalPeers        []AdoptedPeer        `json:"external_peers,omitempty"`
	Audit                *AuditReport         `json:"audit,omitempty"`
	Uplinks              *UplinksReport       `json:"uplinks,omitempty"`
	SmartEntry           *SmartEntryStatus    `json:"smart_entry,omitempty"`
}
