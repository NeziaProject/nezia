// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// AdoptedPeerInput mirrors /agent/v1 AdoptedPeer payloads without importing dataplane.
type AdoptedPeerInput struct {
	PublicKey    string `json:"public_key"`
	AllowedIPs   string `json:"allowed_ips"`
	PresharedKey string `json:"preshared_key,omitempty"`
	ClientName   string `json:"client_name,omitempty"`
	Protocol     string `json:"protocol,omitempty"`
	Interface    string `json:"interface,omitempty"`
}

// AdoptedInstanceInput mirrors /agent/v1 AdoptedInstance payloads.
type AdoptedInstanceInput struct {
	Container    string             `json:"container"`
	Protocol     string             `json:"protocol,omitempty"`
	Engine       string             `json:"engine,omitempty"`
	ConfigPath   string             `json:"config_path"`
	Tool         string             `json:"tool"`
	Version      string             `json:"version"`
	ListenPort   int                `json:"listen_port"`
	ServerPubKey string             `json:"server_public_key,omitempty"`
	SubnetPrefix string             `json:"subnet_prefix,omitempty"`
	Interface    map[string]string  `json:"interface,omitempty"`
	Peers        []AdoptedPeerInput `json:"peers,omitempty"`
}

// RegisterInput is the /agent/v1/register request body.
type RegisterInput struct {
	AgentVersion   string                 `json:"agent_version"`
	SchemaVersions []string               `json:"schema_versions"`
	Capabilities   []string               `json:"capabilities"`
	CPInstanceID   string                 `json:"cp_instance_id,omitempty"`
	Adopted        []AdoptedInstanceInput `json:"adopted,omitempty"`
}

// ReportInput is the /agent/v1/report request body (wire-compatible with ADR-0005 v1 & v2 agents).
type ReportInput struct {
	ReconciledGeneration int64              `json:"reconciled_generation"`
	Health               string             `json:"health"`
	CPInstanceID         string             `json:"cp_instance_id,omitempty"`
	Containers           json.RawMessage    `json:"containers,omitempty"`
	ProvisioningResults  json.RawMessage    `json:"provisioning_results,omitempty"`
	Traffic              []TrafficInput     `json:"traffic,omitempty"`
	RelayStats           json.RawMessage    `json:"relay_stats,omitempty"`
	ExternalPeers        []AdoptedPeerInput `json:"external_peers,omitempty"`
	Audit                json.RawMessage    `json:"audit,omitempty"`
	Uplinks              json.RawMessage    `json:"uplinks,omitempty"`
	SmartEntry           json.RawMessage    `json:"smart_entry,omitempty"`
}

// TrafficInput is one per-peer traffic sample from an agent report.
type TrafficInput struct {
	ClientID      string `json:"client_id"`
	Interface     string `json:"interface,omitempty"`
	RX            int64  `json:"rx"`
	TX            int64  `json:"tx"`
	LastHandshake int64  `json:"last_handshake,omitempty"`
}

// HandleRegister updates node metadata and runs idempotent adopt-v1 on uninitialized nodes.
func (s *Service) HandleRegister(ctx context.Context, node *domain.Node, req *RegisterInput) (int, error) {
	now := time.Now().UTC()
	prevVersion := node.AgentVersion
	node.AgentVersion = req.AgentVersion
	node.LastSeenAt = &now

	imported, err := s.ingestAdoptedInstances(ctx, node, req.Adopted)
	if err != nil {
		return imported, err
	}

	if err := s.Store.UpdateNode(ctx, node); err != nil {
		return imported, err
	}
	s.recordCPOTACapability(ctx, node, req.Capabilities, req.CPInstanceID)
	s.clearCompletedAgentUpgrade(ctx, node, prevVersion)
	s.emit(&plugins.Event{
		Type:    "node.registered",
		NodeID:  node.ID,
		Message: fmt.Sprintf("node %s registered (adopted=%d)", node.Name, imported),
	})
	return imported, nil
}

func (s *Service) ingestAdoptedInstances(ctx context.Context, node *domain.Node, adopted []AdoptedInstanceInput) (int, error) {
	if len(adopted) == 0 {
		return 0, nil
	}
	var primaryAWG, primaryXray *AdoptedInstanceInput
	for i := range adopted {
		inst := &adopted[i]
		proto := defaultProto(inst.Protocol)
		if proto == "awg" && (primaryAWG == nil || (!isModernAWG31(primaryAWG) && isModernAWG31(inst))) {
			primaryAWG = inst
		}
		if proto == "xray" && primaryXray == nil {
			primaryXray = inst
		}
	}
	existingMap := make(map[string]json.RawMessage)
	if prev, lErr := s.Store.ListNodeInterfaces(ctx, node.ID); lErr == nil {
		for i := range prev {
			existingMap[prev[i].Name] = prev[i].ClientParams
		}
	}
	host := extractHost(node.Endpoint)
	activeNames := make([]string, 0, len(adopted))
	for i := range adopted {
		inst := &adopted[i]
		proto := defaultProto(inst.Protocol)
		name := adoptedInterfaceName(inst)
		isPrimary := (primaryAWG == inst) || (primaryAWG == nil && i == 0)
		activeNames = append(activeNames, name)
		_ = s.Store.UpsertNodeInterface(ctx, &domain.NodeInterface{
			NodeID:         node.ID,
			Name:           name,
			Protocol:       domain.Protocol(proto),
			Engine:         domain.DataplaneEngine(defaultEngine(inst.Engine)),
			ContainerName:  inst.Container,
			ConfigPath:     inst.ConfigPath,
			ListenPort:     inst.ListenPort,
			SubnetPrefix:   inst.SubnetPrefix,
			ServerPubKey:   inst.ServerPubKey,
			ClientParams:   buildInterfaceClientMeta(host, inst, isPrimary, node.SafeMerge, existingMap[name]),
			AllowedSources: s.consumePendingInterfaceACL(ctx, node.ID, name),
			Adopted:        true,
			IsPrimary:      isPrimary,
			PeerCount:      len(inst.Peers),
		})
	}
	_ = s.Store.PruneNodeInterfaces(ctx, node.ID, activeNames)

	applyAdoptedNodeConfigs(node, primaryAWG, primaryXray)

	if node.DesiredGeneration > 0 && !node.SafeMerge {
		return 0, nil
	}
	ownerID, err := s.ensureDefaultOwner(ctx)
	if err != nil {
		return 0, err
	}
	nodeProfile, nodeHash := vpn.NodeParamsHash(node.AWGClientParams)
	imported := 0
	for i := range adopted {
		inst := &adopted[i]
		pProf, pHash := classifyAdoptedMode(inst), ""
		if primaryAWG == inst {
			pProf, pHash = nodeProfile, nodeHash
		}
		n, impErr := s.importPeersWithMeta(ctx, node.ID, node.Role, ownerID, adoptedInterfaceName(inst), pProf, pHash, inst.Peers)
		if impErr != nil {
			return imported, impErr
		}
		imported += n
	}
	if node.DesiredGeneration == 0 {
		node.DesiredGeneration = 1
	}
	return imported, nil
}

func (s *Service) importPeers(ctx context.Context, nodeID, ownerID string, peers []AdoptedPeerInput) (int, error) {
	return s.importPeersWithMeta(ctx, nodeID, domain.NodeRoleStandalone, ownerID, "", "", "", peers)
}

func (s *Service) importPeersWithMeta(ctx context.Context, nodeID string, role domain.NodeRole, ownerID, defaultIface, protoProfile, paramsHash string, peers []AdoptedPeerInput) (int, error) {
	imported := 0
	for i, ap := range peers {
		if ap.PublicKey == "" {
			continue
		}
		if _, err := s.Store.GetPeerByNodeClientID(ctx, nodeID, ap.PublicKey); err == nil {
			continue
		}
		name := strings.TrimSpace(ap.ClientName)
		if name == "" {
			name = fmt.Sprintf("Adopted Peer #%d", i+1)
		}
		proto := defaultProto(ap.Protocol)
		iface := ap.Interface
		if iface == "" {
			iface = defaultIface
		}
		if iface == "" {
			if proto == "xray" {
				iface = "amnezia-xray"
			} else {
				iface = "awg0"
			}
		}
		err := s.Store.CreatePeer(ctx, &domain.Peer{
			UserID:          ownerID,
			NodeID:          nodeID,
			InterfaceName:   iface,
			Protocol:        domain.Protocol(proto),
			ClientID:        ap.PublicKey,
			Name:            name,
			Status:          domain.PeerStatusActive,
			Origin:          domain.PeerOriginAdopted,
			DeviceType:      classifyAdoptedDeviceType(role, ap.AllowedIPs),
			PublicKey:       ap.PublicKey,
			PresharedKey:    ap.PresharedKey,
			AllowedIPs:      ap.AllowedIPs,
			ProtocolProfile: protoProfile,
			ParamsHash:      paramsHash,
		})
		if err != nil && !errors.Is(err, domain.ErrConflict) {
			return imported, err
		}
		if err == nil {
			imported++
		}
	}
	return imported, nil
}

func (s *Service) ensureDefaultOwner(ctx context.Context) (string, error) {
	users, _, err := s.Store.ListUsers(ctx, "", 200, 0)
	if err != nil {
		return "", err
	}
	for i := range users {
		if users[i].IsAdmin {
			return users[i].ID, nil
		}
	}
	admin := &domain.User{Username: "admin", FirstName: "Admin", Language: "en", IsAdmin: true}
	if err := s.Store.CreateUser(ctx, admin); err != nil {
		return "", err
	}
	return admin.ID, nil
}
