// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package pgmigrate migrates a Nezia v1 PostgreSQL 17 database into a Nezia 2.0
// SQLite database with N1.3 UUID PK cutover, Argon2id/token preservation,
// AES-256-GCM TOTP sealing, and post-migration integrity verification (ADR-0011).
package pgmigrate

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// V1Snapshot is the canonical JSON representation of a Nezia v1 PostgreSQL 17 database.
type V1Snapshot struct {
	Users            []V1User            `json:"users"`
	AdminAccounts    []V1AdminAccount    `json:"admin_accounts"`
	Nodes            []V1Node            `json:"nodes"`
	VPNConfigs       []V1VPNConfig       `json:"vpn_configs"`
	DeliveryTokens   []V1DeliveryToken   `json:"config_delivery_tokens"`
	RelayForwards    []V1RelayForward    `json:"relay_forwards"`
	VPNRequests      []V1VPNRequest      `json:"vpn_requests"`
	Tickets          []V1Ticket          `json:"tickets"`
	TicketMessages   []V1TicketMessage   `json:"ticket_messages"`
	TrafficSnapshots []V1TrafficSnapshot `json:"traffic_snapshots"`
	AuditLogs        []V1AuditLog        `json:"audit_logs"`
	SystemSettings   []V1SystemSetting   `json:"system_settings"`
}

// V1User mirrors v1 PostgreSQL table users.
type V1User struct {
	InstallationUUID      string  `json:"installation_uuid"`
	APIKeyHash            *string `json:"api_key_hash"`
	TelegramID            int64   `json:"telegram_id"`
	Username              *string `json:"username"`
	FirstName             *string `json:"first_name"`
	LastName              *string `json:"last_name"`
	RegisteredAt          *string `json:"registered_at"`
	IsAdmin               bool    `json:"is_admin"`
	ConsecutiveRejections int     `json:"consecutive_rejections"`
}

// V1AdminAccount mirrors v1 PostgreSQL table admin_accounts.
type V1AdminAccount struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	PasswordHash string  `json:"password_hash"`
	TelegramID   *int64  `json:"telegram_id"`
	TOTPSecret   *string `json:"totp_secret"`
	IsActive     bool    `json:"is_active"`
	CreatedAt    *string `json:"created_at"`
	LastLoginAt  *string `json:"last_login_at"`
}

// V1Node mirrors v1 PostgreSQL table nodes.
type V1Node struct {
	ID                 int64           `json:"id"`
	Name               string          `json:"name"`
	Role               string          `json:"role"`
	Endpoint           *string         `json:"endpoint"`
	OverlayAddr        *string         `json:"overlay_addr"`
	Status             string          `json:"status"`
	CreatedAt          *string         `json:"created_at"`
	DesiredGeneration  int64           `json:"desired_generation"`
	ReportedGeneration int64           `json:"reported_generation"`
	Health             *string         `json:"health"`
	LastSeenAt         *string         `json:"last_seen_at"`
	AgentVersion       *string         `json:"agent_version"`
	PollInterval       int             `json:"poll_interval"`
	AgentTokenHash     *string         `json:"agent_token_hash"`
	AWGServerConfig    json.RawMessage `json:"awg_server_config"`
	XrayServerConfig   json.RawMessage `json:"xray_server_config"`
	AWGClientParams    json.RawMessage `json:"awg_client_params"`
	HardeningProfile   *string         `json:"hardening_profile"`
	LastAudit          json.RawMessage `json:"last_audit"`
}

// V1VPNConfig mirrors v1 PostgreSQL table vpn_configs.
type V1VPNConfig struct {
	ID                int64   `json:"id"`
	UserID            int64   `json:"user_id"`
	UserUUID          *string `json:"user_uuid"`
	NodeID            *int64  `json:"node_id"`
	ClientID          string  `json:"client_id"`
	ProfileName       string  `json:"profile_name"`
	CustomName        *string `json:"custom_name"`
	VPNURI            *string `json:"vpn_uri"`
	Status            string  `json:"status"`
	ExpiresAt         *string `json:"expires_at"`
	PublicKey         *string `json:"public_key"`
	PresharedKey      *string `json:"preshared_key"`
	AllowedIPs        *string `json:"allowed_ips"`
	PendingGeneration *int64  `json:"pending_generation"`
	TrafficRx         int64   `json:"traffic_rx"`
	TrafficTx         int64   `json:"traffic_tx"`
	LastRxCount       int64   `json:"last_rx_count"`
	LastTxCount       int64   `json:"last_tx_count"`
	LastHandshake     *string `json:"last_handshake"`
	AWGCreatedAt      *string `json:"awg_created_at"`
	VLESSCreatedAt    *string `json:"vless_created_at"`
}

// V1DeliveryToken mirrors v1 PostgreSQL table config_delivery_tokens.
type V1DeliveryToken struct {
	ID               string  `json:"id"`
	ConfigID         int64   `json:"config_id"`
	TokenHash        string  `json:"token_hash"`
	CreatedByAdminID int64   `json:"created_by_admin_id"`
	CreatedAt        *string `json:"created_at"`
	ExpiresAt        *string `json:"expires_at"`
	RevokedAt        *string `json:"revoked_at"`
	AccessCount      int64   `json:"access_count"`
	LastAccessedAt   *string `json:"last_accessed_at"`
}

// V1RelayForward mirrors v1 PostgreSQL table relay_forwards.
type V1RelayForward struct {
	ID           int64   `json:"id"`
	RelayNodeID  *int64  `json:"relay_node_id"`
	TargetNodeID int64   `json:"target_node_id"`
	Protocol     string  `json:"protocol"`
	ListenHost   string  `json:"listen_host"`
	ListenPort   int     `json:"listen_port"`
	TargetPort   int     `json:"target_port"`
	Region       string  `json:"region"`
	Label        string  `json:"label"`
	IsDefault    bool    `json:"is_default"`
	Enabled      bool    `json:"enabled"`
	BytesIn      int64   `json:"bytes_in"`
	BytesOut     int64   `json:"bytes_out"`
	LastBytesIn  int64   `json:"last_bytes_in"`
	LastBytesOut int64   `json:"last_bytes_out"`
	PacketsIn    int64   `json:"packets_in"`
	PacketsOut   int64   `json:"packets_out"`
	CreatedAt    *string `json:"created_at"`
}

// V1VPNRequest mirrors v1 PostgreSQL table vpn_requests.
type V1VPNRequest struct {
	ID            int64   `json:"id"`
	UserID        int64   `json:"user_id"`
	UserUUID      *string `json:"user_uuid"`
	Protocol      string  `json:"protocol"`
	RequestedName *string `json:"requested_name"`
	Status        string  `json:"status"`
	RequestedAt   *string `json:"requested_at"`
}

// V1Ticket mirrors v1 PostgreSQL table tickets.
type V1Ticket struct {
	ID        int64   `json:"id"`
	UserID    int64   `json:"user_id"`
	UserUUID  *string `json:"user_uuid"`
	Topic     string  `json:"topic"`
	Category  *string `json:"category"`
	Status    string  `json:"status"`
	CreatedAt *string `json:"created_at"`
	UpdatedAt *string `json:"updated_at"`
}

// V1TicketMessage mirrors v1 PostgreSQL table ticket_messages.
type V1TicketMessage struct {
	ID        int64   `json:"id"`
	TicketID  int64   `json:"ticket_id"`
	SenderID  int64   `json:"sender_id"`
	Text      string  `json:"text"`
	CreatedAt *string `json:"created_at"`
}

// V1TrafficSnapshot mirrors v1 PostgreSQL table traffic_snapshots.
type V1TrafficSnapshot struct {
	ID         int64   `json:"id"`
	ConfigID   int64   `json:"config_id"`
	UserID     int64   `json:"user_id"`
	RxBytes    int64   `json:"rx_bytes"`
	TxBytes    int64   `json:"tx_bytes"`
	CapturedAt *string `json:"captured_at"`
}

// V1AuditLog mirrors v1 PostgreSQL table audit_logs.
type V1AuditLog struct {
	ID        int64           `json:"id"`
	AdminID   int64           `json:"admin_id"`
	Action    string          `json:"action"`
	TargetID  *string         `json:"target_id"`
	Details   json.RawMessage `json:"details"`
	CreatedAt *string         `json:"created_at"`
}

// V1SystemSetting mirrors v1 PostgreSQL table system_settings.
type V1SystemSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// LoadSnapshotJSON reads and parses a V1Snapshot JSON file.
func LoadSnapshotJSON(path string) (*V1Snapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read v1 snapshot %s: %w", path, err)
	}
	return ParseSnapshot(raw)
}

// ParseSnapshot decodes a V1Snapshot from JSON bytes.
func ParseSnapshot(raw []byte) (*V1Snapshot, error) {
	var snap V1Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("decode v1 snapshot json: %w", err)
	}
	return &snap, nil
}

func parsePGTime(raw *string, fallback time.Time) time.Time {
	t := parsePGTimePtr(raw)
	if t == nil {
		return fallback
	}
	return *t
}

func parsePGTimePtr(raw *string) *time.Time {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999-07:00",
		"2006-01-02 15:04:05.999999-07",
		"2006-01-02 15:04:05.999999+00",
		"2006-01-02 15:04:05-07",
		"2006-01-02 15:04:05+00",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}
