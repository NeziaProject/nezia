// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

// LegacyInterfaceInfo describes an active legacy (< 3.1) AWG interface on a node.
type LegacyInterfaceInfo struct {
	Name       string `json:"name"`
	Container  string `json:"container,omitempty"`
	Engine     string `json:"engine"`
	Mode       string `json:"mode"`
	ListenPort int    `json:"listen_port"`
	PeerCount  int    `json:"peer_count"`
	DisableCmd string `json:"disable_cmd"`
}

// NodeLegacySummary summarizes legacy AWG exposure and parallel 3.1+ cutover readiness on one node.
type NodeLegacySummary struct {
	HasLegacy        bool                  `json:"has_legacy"`
	HasModernTarget  bool                  `json:"has_modern_target"`
	ModernInterface  string                `json:"modern_interface,omitempty"`
	LegacyInterfaces []LegacyInterfaceInfo `json:"legacy_interfaces,omitempty"`
}

// MigratedPeerDelivery holds one newly provisioned AWG 3.1+ replacement config ready to send to a user.
type MigratedPeerDelivery struct {
	PeerID       string `json:"peer_id"`
	SourcePeerID string `json:"source_peer_id"`
	UserID       string `json:"user_id"`
	TelegramID   *int64 `json:"telegram_id,omitempty"`
	Name         string `json:"name"`
	AllowedIPs   string `json:"allowed_ips"`
	VPNURI       string `json:"vpn_uri"`
	ShareTextRU  string `json:"share_text_ru"`
	ShareTextEN  string `json:"share_text_en"`
	Notified     bool   `json:"notified"`
}

// MigrateLegacySummary is the response for POST /api/v1/nodes/{id}/migrate-legacy.
type MigrateLegacySummary struct {
	NodeID          string                 `json:"node_id"`
	LegacyInterface string                 `json:"legacy_interface"`
	TargetInterface string                 `json:"target_interface,omitempty"`
	Migrated        int                    `json:"migrated"`
	Skipped         int                    `json:"skipped"`
	DisabledLegacy  int                    `json:"disabled_legacy"`
	DisableCmd      string                 `json:"disable_cmd,omitempty"`
	Deliveries      []MigratedPeerDelivery `json:"deliveries,omitempty"`
}

// InspectNodeLegacy inspects all interfaces on a node to detect unsafe AWG < 3.1 alongside modern 3.1+.
func (s *Service) InspectNodeLegacy(ctx context.Context, node *domain.Node, allPeers []domain.Peer) NodeLegacySummary {
	var out NodeLegacySummary
	ifaces, err := s.Store.ListNodeInterfaces(ctx, node.ID)
	if err != nil {
		return out
	}
	auditModes := extractAuditModes(node.LastAudit)
	if nodeHasModernAWG(node.AWGClientParams) {
		out.HasModernTarget = true
		out.ModernInterface = primaryAWGInterfaceName(node.AWGServerConfig)
	}
	for i := range ifaces {
		ifc := &ifaces[i]
		if ifc.Protocol != domain.ProtocolAWG {
			continue
		}
		mode := interfaceProtocolMode(ifc, auditModes)
		if mode == "3.1-mode-a" {
			out.HasModernTarget = true
			if out.ModernInterface == "" {
				out.ModernInterface = ifc.Name
			}
			continue
		}
		if mode != "1.0" && mode != "1.5" && mode != "2.0" {
			continue
		}
		activeCount := 0
		for j := range allPeers {
			p := &allPeers[j]
			if p.NodeID == node.ID && p.Protocol == domain.ProtocolAWG &&
				p.InterfaceName == ifc.Name &&
				(p.Status == domain.PeerStatusActive || p.Status == domain.PeerStatusProvisioning) {
				activeCount++
			}
		}
		out.HasLegacy = true
		out.LegacyInterfaces = append(out.LegacyInterfaces, LegacyInterfaceInfo{
			Name:       ifc.Name,
			Container:  ifc.ContainerName,
			Engine:     string(ifc.Engine),
			Mode:       mode,
			ListenPort: ifc.ListenPort,
			PeerCount:  activeCount,
			DisableCmd: buildLegacyDisableCmd(ifc),
		})
	}
	return out
}

// MigrateLegacyPeers performs either Phase 1 (zero-downtime parallel issuance of AWG 3.1+ peers)
// or Phase 2 (disableLegacy=true: pauses old legacy peers and returns shutdown command).
func (s *Service) MigrateLegacyPeers(
	ctx context.Context,
	nodeID, legacyIface string,
	disableLegacy bool,
	actorID, contour string,
) (*MigrateLegacySummary, []*domain.Peer, []*domain.User, error) {
	node, err := s.Store.GetNodeByID(ctx, nodeID)
	if err != nil {
		return nil, nil, nil, err
	}
	peers, _, err := s.Store.ListPeers(ctx, &store.PeerFilter{NodeID: node.ID, Limit: 500})
	if err != nil {
		return nil, nil, nil, err
	}
	info := s.InspectNodeLegacy(ctx, node, peers)
	var chosen *LegacyInterfaceInfo
	for i := range info.LegacyInterfaces {
		if legacyIface == "" || info.LegacyInterfaces[i].Name == legacyIface {
			chosen = &info.LegacyInterfaces[i]
			break
		}
	}
	if chosen == nil {
		return nil, nil, nil, fmt.Errorf("%w: no legacy (< 3.1) AWG interface found on node", domain.ErrInvalidInput)
	}

	sum := &MigrateLegacySummary{
		NodeID:          node.ID,
		LegacyInterface: chosen.Name,
		TargetInterface: info.ModernInterface,
		DisableCmd:      chosen.DisableCmd,
	}

	if disableLegacy {
		for i := range peers {
			p := &peers[i]
			if p.Protocol == domain.ProtocolAWG && p.InterfaceName == chosen.Name &&
				(p.Status == domain.PeerStatusActive || p.Status == domain.PeerStatusProvisioning) {
				p.Status = domain.PeerStatusDisabled
				if uErr := s.Store.UpdatePeer(ctx, p); uErr == nil {
					sum.DisabledLegacy++
				}
			}
		}
		_, _ = s.Store.BumpNodeGeneration(ctx, node.ID)
		_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
			ActorID: actorID, Contour: contour, Action: "disable_legacy_peers", TargetID: node.ID,
		})
		return sum, nil, nil, nil
	}

	if !info.HasModernTarget || info.ModernInterface == "" || info.ModernInterface == chosen.Name {
		return nil, nil, nil, fmt.Errorf("%w: no parallel AWG 3.1+ Mode A target interface detected yet", domain.ErrInvalidInput)
	}

	existingNames := make(map[string]bool, len(peers))
	for i := range peers {
		if peers[i].InterfaceName == info.ModernInterface {
			existingNames[peers[i].Name] = true
		}
	}

	var notifyPeers []*domain.Peer
	var notifyUsers []*domain.User
	for i := range peers {
		p := &peers[i]
		if p.Protocol != domain.ProtocolAWG || p.InterfaceName != chosen.Name ||
			(p.Status != domain.PeerStatusActive && p.Status != domain.PeerStatusProvisioning) {
			continue
		}
		newName := strings.TrimSpace(p.Name) + " (AWG 3.1)"
		if existingNames[newName] {
			sum.Skipped++
			continue
		}
		res, pErr := s.ProvisionPeer(ctx, &ProvisionInput{
			UserID:        p.UserID,
			NodeID:        node.ID,
			InterfaceName: info.ModernInterface,
			Protocol:      domain.ProtocolAWG,
			Name:          newName,
			DeviceType:    p.DeviceType,
			RoutedCIDRs:   p.RoutedCIDRs,
			ActorID:       actorID,
			Contour:       contour,
		})
		if pErr != nil {
			sum.Skipped++
			continue
		}
		existingNames[newName] = true
		sum.Migrated++
		u, _ := s.Store.GetUserByID(ctx, p.UserID)
		deliv := MigratedPeerDelivery{
			PeerID:       res.Peer.ID,
			SourcePeerID: p.ID,
			UserID:       p.UserID,
			Name:         res.Peer.Name,
			AllowedIPs:   res.Peer.AllowedIPs,
			VPNURI:       res.VPNURI,
			ShareTextRU:  buildUpgradeShareText("ru", res.Peer.Name, res.VPNURI),
			ShareTextEN:  buildUpgradeShareText("en", res.Peer.Name, res.VPNURI),
		}
		if u != nil && u.TelegramID != nil {
			deliv.TelegramID = u.TelegramID
			notifyPeers = append(notifyPeers, res.Peer)
			notifyUsers = append(notifyUsers, u)
		}
		sum.Deliveries = append(sum.Deliveries, deliv)
	}
	return sum, notifyPeers, notifyUsers, nil
}
