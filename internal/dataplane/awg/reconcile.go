// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package awg reconciles WireGuard/AmneziaWG peers across kernel, userspace, and Docker targets.
// It supports Safe-Merge mode for Nezia Lite (preserving externally added peers instead of pruning them).
package awg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// ServerConfig is the typed subset of opaque AWG server_config.
type ServerConfig struct {
	Version    string            `json:"version"`
	Tool       string            `json:"tool"`      // awg | wg
	Container  string            `json:"container"` // "host" | docker container name
	ConfigPath string            `json:"config_path"`
	ListenPort int               `json:"listen_port"`
	Interface  map[string]string `json:"interface"`
}

// ParseServerConfig decodes ContainerSpec.ServerConfig for AWG.
func ParseServerConfig(raw json.RawMessage) (*ServerConfig, error) {
	var sc ServerConfig
	if err := json.Unmarshal(raw, &sc); err != nil {
		return nil, fmt.Errorf("decode awg server_config: %w", err)
	}
	if sc.Tool == "" {
		sc.Tool = "awg"
	}
	if sc.Tool != "awg" && sc.Tool != "wg" {
		return nil, fmt.Errorf("unsupported awg tool %q", sc.Tool)
	}
	if strings.TrimSpace(sc.ConfigPath) == "" {
		return nil, errors.New("awg server_config missing config_path")
	}
	return &sc, nil
}

// Target abstracts command/file execution on host (kernel/userspace) or Docker container.
type Target interface {
	Exec(ctx context.Context, args ...string) ([]byte, error)
	ReadFile(ctx context.Context, filePath string) ([]byte, error)
	WriteFile(ctx context.Context, filePath string, data []byte) error
}

// SyncResult reports peer reconcile deltas and any Safe-Merge discovered external peers.
type SyncResult struct {
	Added         int
	Removed       int
	ExternalPeers []agentv1.AdoptedPeer
}

// Sync reconciles the target's [Peer] blocks against desired while preserving [Interface] verbatim.
// When safeMerge is true (Nezia Lite), unknown peers already present on disk are preserved
// and returned in ExternalPeers for automatic adoption into the Management Plane.
func Sync(
	ctx context.Context,
	target Target,
	sc *ServerConfig,
	desired []agentv1.Peer,
	safeMerge bool,
) (*SyncResult, error) {
	raw, err := target.ReadFile(ctx, sc.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", sc.ConfigPath, err)
	}
	ifaceBlock, existingPeers := ParsePeerBlocks(string(raw))

	desiredByKey := make(map[string]agentv1.Peer, len(desired))
	for _, p := range desired {
		desiredByKey[p.PublicKey] = p
	}
	existingByKey := make(map[string]agentv1.Peer, len(existingPeers))
	for _, p := range existingPeers {
		existingByKey[p.PublicKey] = p
	}

	finalPeers := make([]agentv1.Peer, 0, len(desired)+len(existingPeers))
	finalPeers = append(finalPeers, desired...)

	res := &SyncResult{}
	for _, p := range desired {
		if _, ok := existingByKey[p.PublicKey]; !ok {
			res.Added++
		}
	}
	iface := IfaceName(sc.ConfigPath)
	for _, ep := range existingPeers {
		if _, ok := desiredByKey[ep.PublicKey]; ok {
			continue
		}
		if safeMerge {
			finalPeers = append(finalPeers, ep)
			res.ExternalPeers = append(res.ExternalPeers, agentv1.AdoptedPeer{
				PublicKey:    ep.PublicKey,
				AllowedIPs:   ep.AllowedIPs,
				PresharedKey: ep.PresharedKey,
				Protocol:     "awg",
				Interface:    iface,
			})
		} else {
			res.Removed++
		}
	}

	// Best-effort pre-reconcile backup before mutating the live config.
	_ = target.WriteFile(ctx, sc.ConfigPath+".nezia.bak", raw)

	rebuilt := strings.TrimRight(ifaceBlock, "\n") + "\n" + renderPeers(finalPeers)
	if err := target.WriteFile(ctx, sc.ConfigPath, []byte(rebuilt)); err != nil {
		return nil, fmt.Errorf("write %s: %w", sc.ConfigPath, err)
	}
	if err := applySyncConf(ctx, target, sc); err != nil {
		return nil, err
	}
	if err := syncPeerRoutes(ctx, target, iface, ifaceBlock, existingPeers, finalPeers); err != nil {
		return nil, err
	}
	return res, nil
}

// ParsePeerBlocks splits a WireGuard/AWG INI config into the [Interface] prefix and parsed [Peer] entries.
func ParsePeerBlocks(conf string) (ifaceBlock string, peers []agentv1.Peer) {
	idx := strings.Index(strings.ToLower(conf), "[peer]")
	if idx == -1 {
		return conf, nil
	}
	ifaceBlock = conf[:idx]
	var cur *agentv1.Peer
	flush := func() {
		if cur != nil && cur.PublicKey != "" && cur.AllowedIPs != "" {
			peers = append(peers, *cur)
		}
		cur = nil
	}
	for raw := range strings.SplitSeq(conf[idx:], "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			if strings.EqualFold(line, "[Peer]") {
				cur = &agentv1.Peer{}
			}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "PublicKey":
			cur.PublicKey = strings.TrimSpace(v)
		case "PresharedKey":
			cur.PresharedKey = strings.TrimSpace(v)
		case "AllowedIPs":
			cur.AllowedIPs = strings.TrimSpace(v)
		}
	}
	flush()
	return ifaceBlock, peers
}

// CollectTraffic parses `<tool> show <iface> dump` output into per-peer traffic & handshake samples.
func CollectTraffic(ctx context.Context, target Target, tool, iface string) ([]agentv1.TrafficSample, error) {
	if tool == "" {
		tool = "awg"
	}
	out, err := target.Exec(ctx, tool, "show", iface, "dump")
	if err != nil {
		return nil, fmt.Errorf("%s show %s dump: %w", tool, iface, err)
	}
	return ParseShowDump(string(out), iface), nil
}

// ParseShowDump parses tab-separated `awg show <iface> dump` lines (skipping the header line).
func ParseShowDump(raw, iface string) []agentv1.TrafficSample {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) <= 1 {
		return nil
	}
	samples := make([]agentv1.TrafficSample, 0, len(lines)-1)
	for _, line := range lines[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) < 7 {
			continue
		}
		hs, _ := strconv.ParseInt(fields[4], 10, 64)
		rx, _ := strconv.ParseInt(fields[5], 10, 64)
		tx, _ := strconv.ParseInt(fields[6], 10, 64)
		samples = append(samples, agentv1.TrafficSample{
			ClientID:      fields[0],
			Interface:     iface,
			RX:            rx,
			TX:            tx,
			LastHandshake: hs,
		})
	}
	return samples
}

// IfaceName derives the WireGuard/AWG interface name from a config path (awg0.conf -> awg0).
func IfaceName(configPath string) string {
	return strings.TrimSuffix(path.Base(configPath), ".conf")
}

func renderPeers(peers []agentv1.Peer) string {
	var b strings.Builder
	for _, p := range peers {
		b.WriteString("\n[Peer]\nPublicKey = ")
		b.WriteString(p.PublicKey)
		b.WriteString("\n")
		if p.PresharedKey != "" {
			b.WriteString("PresharedKey = ")
			b.WriteString(p.PresharedKey)
			b.WriteString("\n")
		}
		b.WriteString("AllowedIPs = ")
		b.WriteString(p.AllowedIPs)
		b.WriteString("\n")
	}
	return b.String()
}

func applySyncConf(ctx context.Context, target Target, sc *ServerConfig) error {
	iface := IfaceName(sc.ConfigPath)
	script := fmt.Sprintf("%s syncconf \"$1\" <(%s-quick strip \"$2\")", sc.Tool, sc.Tool)
	if _, err := target.Exec(ctx, "bash", "-c", script, "_", iface, sc.ConfigPath); err != nil {
		return fmt.Errorf("syncconf %s: %w", iface, err)
	}
	return nil
}
