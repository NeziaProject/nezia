// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func inferEngineAndIface(awgServerCfg json.RawMessage, role domain.NodeRole) (engine domain.DataplaneEngine, iface string) {
	var cfg struct {
		Container  string `json:"container"`
		ConfigPath string `json:"config_path"`
	}
	_ = json.Unmarshal(cleanJSON(awgServerCfg), &cfg)
	iface = "awg0"
	if p := strings.TrimSpace(cfg.ConfigPath); p != "" {
		base := strings.TrimSuffix(filepath.Base(p), ".conf")
		if base != "" {
			iface = base
		}
	}
	ctr := strings.ToLower(strings.TrimSpace(cfg.Container))
	switch {
	case ctr == "host":
		return domain.EngineKernel, iface
	case ctr != "":
		return domain.EngineDocker, iface
	case role == domain.NodeRoleRelay:
		return domain.EngineKernel, iface
	default:
		return domain.EngineAuto, iface
	}
}

func extractNodeInterfaces(
	nodeID string,
	engine domain.DataplaneEngine,
	awgSrv json.RawMessage,
	clientParams json.RawMessage,
	lastAudit json.RawMessage,
	now time.Time,
) []domain.NodeInterface {
	var audit struct {
		Instances []struct {
			Name       string `json:"name"`
			Runtime    string `json:"runtime"`
			Protocol   string `json:"protocol"`
			ListenPort int    `json:"listen_port"`
			PeersCount int    `json:"peers_count"`
			RXBytes    int64  `json:"rx_bytes"`
			TXBytes    int64  `json:"tx_bytes"`
		} `json:"instances"`
	}
	_ = json.Unmarshal(cleanJSON(lastAudit), &audit)
	var srv struct {
		Container  string `json:"container"`
		ConfigPath string `json:"config_path"`
		ListenPort int    `json:"listen_port"`
	}
	_ = json.Unmarshal(cleanJSON(awgSrv), &srv)
	var cp struct {
		ServerPubKey string `json:"server_public_key"`
		SubnetPrefix string `json:"subnet_prefix"`
	}
	_ = json.Unmarshal(clientParams, &cp)

	if len(audit.Instances) > 0 {
		out := make([]domain.NodeInterface, 0, len(audit.Instances))
		seen := make(map[string]bool, len(audit.Instances))
		for idx, inst := range audit.Instances {
			name := strings.TrimSpace(inst.Name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			proto := domain.ProtocolAWG
			if strings.Contains(strings.ToLower(inst.Protocol), "xray") {
				proto = domain.ProtocolXray
			}
			eng := engine
			if strings.Contains(inst.Runtime, "docker") {
				eng = domain.EngineDocker
			} else if strings.Contains(inst.Runtime, "kernel") {
				eng = domain.EngineKernel
			}
			ni := domain.NodeInterface{
				ID:         deterministicUUID("node_iface", nodeID+":"+name),
				NodeID:     nodeID,
				Name:       name,
				Protocol:   proto,
				Engine:     eng,
				ListenPort: inst.ListenPort,
				IsPrimary:  idx == 0,
				RxBytes:    inst.RXBytes,
				TxBytes:    inst.TXBytes,
				PeerCount:  inst.PeersCount,
				UpdatedAt:  now,
			}
			if idx == 0 {
				ni.ContainerName = srv.Container
				ni.ConfigPath = srv.ConfigPath
				ni.ServerPubKey = cp.ServerPubKey
				ni.SubnetPrefix = cp.SubnetPrefix
				ni.ClientParams = clientParams
			}
			out = append(out, ni)
		}
		if len(out) > 0 {
			return out
		}
	}
	if len(cleanJSON(awgSrv)) == 0 {
		return nil
	}
	_, iface := inferEngineAndIface(awgSrv, domain.NodeRoleStandalone)
	return []domain.NodeInterface{{
		ID:            deterministicUUID("node_iface", nodeID+":"+iface),
		NodeID:        nodeID,
		Name:          iface,
		Protocol:      domain.ProtocolAWG,
		Engine:        engine,
		ContainerName: srv.Container,
		ConfigPath:    srv.ConfigPath,
		ListenPort:    srv.ListenPort,
		SubnetPrefix:  cp.SubnetPrefix,
		ServerPubKey:  cp.ServerPubKey,
		ClientParams:  clientParams,
		IsPrimary:     true,
		UpdatedAt:     now,
	}}
}
