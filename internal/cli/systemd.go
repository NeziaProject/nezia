// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ServeUnitConfig configures the unprivileged nezia.service unit (ADR-0011 §2).
type ServeUnitConfig struct {
	BinPath        string
	DataDir        string
	EnvFile        string
	NeedBindLowTCP bool // True when --domain (:443) or --vpn-addr (:443) binds < 1024
}

// AgentUnitConfig configures the minimal-privilege nezia-agent.service unit.
type AgentUnitConfig struct {
	BinPath     string
	Subcommand  string // "agent" for unified nezia binary, "" for standalone nezia-agent
	EnvFile     string
	AllowDocker bool // True for Nezia Lite / Docker dataplane adoption
}

// RenderServeUnit returns the privilege-separated systemd unit for unprivileged `nezia serve`.
// It NEVER grants root, CAP_NET_ADMIN, or docker.sock access.
func RenderServeUnit(cfg *ServeUnitConfig) string {
	bin := defaultStr(cfg.BinPath, "/usr/local/bin/nezia")
	envFile := defaultStr(cfg.EnvFile, "/etc/nezia/serve.env")
	caps := ""
	if cfg.NeedBindLowTCP {
		caps = "CAP_NET_BIND_SERVICE"
	}
	return fmt.Sprintf(`[Unit]
Description=Nezia 2.0 Control Plane (Unprivileged API, WebUI, SQLite, Bot)
Documentation=https://github.com/NeziaProject/nezia
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=nezia
Group=nezia
RuntimeDirectory=nezia
RuntimeDirectoryMode=0750
StateDirectory=nezia
StateDirectoryMode=0750
EnvironmentFile=-%s
ExecStart=%s serve
Restart=on-failure
RestartSec=3s
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
ReadWritePaths=%s /run/nezia
CapabilityBoundingSet=%s
AmbientCapabilities=%s
LockPersonality=yes
RestrictNamespaces=yes
RestrictSUIDSGID=yes

[Install]
WantedBy=multi-user.target
`, envFile, bin, defaultStr(cfg.DataDir, "/var/lib/nezia"), caps, caps)
}

// RenderAgentUnit returns the minimal-privilege systemd unit for pull-only `nezia agent`.
func RenderAgentUnit(cfg *AgentUnitConfig) string {
	bin := defaultStr(cfg.BinPath, "/usr/local/bin/nezia")
	envFile := defaultStr(cfg.EnvFile, "/etc/nezia/agent.env")
	execLine := bin
	if strings.TrimSpace(cfg.Subcommand) != "" {
		execLine = bin + " " + strings.TrimSpace(cfg.Subcommand)
	}
	extraGroups := "nezia"
	after := "network-online.target nezia.service"
	if cfg.AllowDocker {
		extraGroups = "nezia docker"
		after += " docker.service"
	}
	return fmt.Sprintf(`[Unit]
Description=Nezia 2.0 Pull-Only Dataplane Agent (/agent/v1)
Documentation=https://github.com/NeziaProject/nezia
After=%s
Wants=network-online.target

[Service]
Type=simple
SupplementaryGroups=%s
EnvironmentFile=-%s
ExecStart=%s
Restart=on-failure
RestartSec=5s
NoNewPrivileges=yes
PrivateTmp=yes
ProtectHome=yes
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_DAC_OVERRIDE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW

[Install]
WantedBy=multi-user.target
`, after, extraGroups, envFile, execLine)
}

// RenderEnvFile formats key=value pairs safely for systemd EnvironmentFile= (0600).
func RenderEnvFile(pairs [][2]string) string {
	var b strings.Builder
	b.WriteString("# Managed by nezia bootstrap (mode 0600)\n")
	for _, kv := range pairs {
		val := strings.ReplaceAll(kv[1], "\n", "")
		val = strings.ReplaceAll(val, "\r", "")
		if val == "" {
			continue
		}
		fmt.Fprintf(&b, "%s=%s\n", kv[0], val)
	}
	return b.String()
}

// WriteFileAtomic writes content to path via temp file + rename with explicit file mode.
func WriteFileAtomic(path, content string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".nezia-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	cleanup = false
	return nil
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}
