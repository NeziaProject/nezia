// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package xray reconciles multi-protocol Xray (VLESS, VMess, Trojan, Shadowsocks)
// inbounds with Safe-Merge support and pre-reconcile backups (ADR-0007 §3).
package xray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// DefaultFlow is the default VLESS flow when omitted.
const DefaultFlow = "xtls-rprx-vision"

// ServerConfig is the typed view of opaque Xray server_config.
type ServerConfig struct {
	Container  string `json:"container"`
	ConfigPath string `json:"config_path"`
	InboundTag string `json:"inbound_tag,omitempty"`
	Protocol   string `json:"protocol,omitempty"` // vless | vmess | trojan | shadowsocks
	Flow       string `json:"flow,omitempty"`
}

// ParseServerConfig decodes ContainerSpec.ServerConfig for Xray.
func ParseServerConfig(raw json.RawMessage) (*ServerConfig, error) {
	var sc ServerConfig
	if err := json.Unmarshal(raw, &sc); err != nil {
		return nil, fmt.Errorf("decode xray server_config: %w", err)
	}
	if strings.TrimSpace(sc.ConfigPath) == "" {
		return nil, errors.New("xray server_config missing config_path")
	}
	if sc.Flow == "" {
		sc.Flow = DefaultFlow
	}
	return &sc, nil
}

// Target abstracts file/restart operations on host or Docker container.
type Target interface {
	ReadFile(ctx context.Context, path string) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte) error
	Restart(ctx context.Context) error
}

// SyncResult reports Xray client reconcile deltas and Safe-Merge external clients.
type SyncResult struct {
	Added           int
	Removed         int
	ExternalClients []agentv1.AdoptedPeer
}

// Sync reconciles clients in the target inbound of server.json and restarts only when changed.
func Sync(
	ctx context.Context,
	target Target,
	sc *ServerConfig,
	desired []agentv1.XrayClient,
	safeMerge bool,
) (*SyncResult, error) {
	raw, err := target.ReadFile(ctx, sc.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", sc.ConfigPath, err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", sc.ConfigPath, err)
	}

	inboundProto, settings, existingEntries, err := locateInbound(doc, sc.InboundTag)
	if err != nil {
		return nil, err
	}
	proto := strings.ToLower(strings.TrimSpace(sc.Protocol))
	if proto == "" {
		proto = inboundProto
	}

	desiredByKey := make(map[string]map[string]any, len(desired))
	newClients := make([]any, 0, len(desired)+len(existingEntries))
	for i := range desired {
		entry, key := encodeClient(&desired[i], proto, sc.Flow)
		if key == "" {
			continue
		}
		desiredByKey[key] = entry
		newClients = append(newClients, entry)
	}

	existingByKey := make(map[string]map[string]any, len(existingEntries))
	for _, entry := range existingEntries {
		if key := clientKey(entry, proto); key != "" {
			existingByKey[key] = entry
		}
	}

	res := &SyncResult{}
	for k := range desiredByKey {
		if _, ok := existingByKey[k]; !ok {
			res.Added++
		}
	}
	for k, entry := range existingByKey {
		if _, ok := desiredByKey[k]; ok {
			continue
		}
		if safeMerge {
			newClients = append(newClients, entry)
			email, _ := entry["email"].(string)
			res.ExternalClients = append(res.ExternalClients, agentv1.AdoptedPeer{
				PublicKey:  k,
				ClientName: email,
				Protocol:   "xray",
				Interface:  sc.InboundTag,
			})
		} else {
			res.Removed++
		}
	}

	if res.Added == 0 && res.Removed == 0 {
		return res, nil
	}

	_ = target.WriteFile(ctx, sc.ConfigPath+".nezia.bak", raw)
	settings["clients"] = newClients
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", sc.ConfigPath, err)
	}
	if err := target.WriteFile(ctx, sc.ConfigPath, out); err != nil {
		return nil, fmt.Errorf("write %s: %w", sc.ConfigPath, err)
	}
	if err := target.Restart(ctx); err != nil {
		// Roll back server.json if container failed to restart with the new config (M-17).
		_ = target.WriteFile(ctx, sc.ConfigPath, raw)
		return nil, fmt.Errorf("restart %s: %w", sc.Container, err)
	}
	return res, nil
}

func locateInbound(doc map[string]any, tag string) (proto string, settings map[string]any, existing []map[string]any, err error) {
	inbounds, ok := doc["inbounds"].([]any)
	if !ok || len(inbounds) == 0 {
		return "", nil, nil, errors.New("server.json has no inbounds")
	}
	var chosen map[string]any
	for _, item := range inbounds {
		m, isObj := item.(map[string]any)
		if !isObj {
			continue
		}
		if tag == "" {
			chosen = m
			break
		}
		if t, _ := m["tag"].(string); t == tag {
			chosen = m
			break
		}
	}
	if chosen == nil {
		return "", nil, nil, fmt.Errorf("inbound tag %q not found in server.json", tag)
	}
	proto, _ = chosen["protocol"].(string)
	settings, ok = chosen["settings"].(map[string]any)
	if !ok {
		return "", nil, nil, errors.New("selected inbound has no settings object")
	}
	if list, isList := settings["clients"].([]any); isList {
		for _, item := range list {
			if m, isObj := item.(map[string]any); isObj {
				existing = append(existing, m)
			}
		}
	}
	return strings.ToLower(proto), settings, existing, nil
}

func encodeClient(cl *agentv1.XrayClient, proto, defaultFlow string) (entry map[string]any, key string) {
	p := strings.ToLower(strings.TrimSpace(cl.Protocol))
	if p == "" {
		p = proto
	}
	entry = make(map[string]any, 4)
	switch p {
	case "trojan":
		key = cl.Password
		if key == "" {
			key = cl.ID
		}
		entry["password"] = key
	case "shadowsocks":
		key = cl.Password
		if key == "" {
			key = cl.ID
		}
		entry["password"] = key
		if cl.Method != "" {
			entry["method"] = cl.Method
		}
	case "vmess":
		key = cl.ID
		entry["id"] = key
	default: // vless
		key = cl.ID
		entry["id"] = key
		flow := cl.Flow
		if flow == "" {
			flow = defaultFlow
		}
		if flow != "" {
			entry["flow"] = flow
		}
	}
	if cl.Email != "" {
		entry["email"] = cl.Email
	}
	return entry, key
}

func clientKey(m map[string]any, proto string) string {
	switch proto {
	case "trojan", "shadowsocks":
		if pw, ok := m["password"].(string); ok && pw != "" {
			return pw
		}
	}
	if id, ok := m["id"].(string); ok && id != "" {
		return id
	}
	if pw, ok := m["password"].(string); ok {
		return pw
	}
	return ""
}
