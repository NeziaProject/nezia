// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// ProvisionInput specifies parameters for creating a managed AWG 3.1+ or Xray peer.
type ProvisionInput struct {
	UserID        string
	NodeID        string
	InterfaceName string
	Protocol      domain.Protocol
	Name          string
	DeviceType    domain.DeviceType
	RoutedCIDRs   string
	TunnelMode    string // full (default) | split (Roam / Home LAN only)
	SplitCIDRs    string // Optional explicit CIDRs for split tunnel mode
	ExpiryDays    int
	ActorID       string
	Contour       string
}

// ProvisionResult contains the persisted peer and precomputed client delivery flags.
type ProvisionResult struct {
	Peer          *domain.Peer
	VPNURI        string
	HasConf       bool
	HasDoubleDash bool
	QRAllowed     bool
}

// SelectDefaultNode picks the preferred client-facing node (entry -> standalone -> exit, never relay).
func (s *Service) SelectDefaultNode(ctx context.Context) (*domain.Node, error) {
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	priority := []domain.NodeRole{
		domain.NodeRoleEntry,
		domain.NodeRoleStandalone,
		domain.NodeRoleExit,
	}
	for _, role := range priority {
		for i := range nodes {
			n := &nodes[i]
			if n.Role == role && n.Status == domain.NodeStatusActive {
				return n, nil
			}
		}
	}
	return nil, domain.ErrNotFound
}

// ProvisionPeer allocates keys and tunnel IP, renders AWG 3.1+ artifacts, and bumps node generation.
func (s *Service) ProvisionPeer(ctx context.Context, in *ProvisionInput) (*ProvisionResult, error) {
	if in == nil {
		return nil, domain.ErrInvalidInput
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: peer name is required", domain.ErrInvalidInput)
	}

	var (
		node *domain.Node
		err  error
	)
	if strings.TrimSpace(in.NodeID) != "" {
		node, err = s.Store.GetNodeByID(ctx, in.NodeID)
	} else {
		node, err = s.SelectDefaultNode(ctx)
	}
	if err != nil {
		return nil, err
	}

	userID := strings.TrimSpace(in.UserID)
	if userID == "" {
		userID, err = s.ensureDefaultOwner(ctx)
		if err != nil {
			return nil, err
		}
	}

	if in.Protocol == domain.ProtocolXray || (in.Protocol == "" && len(node.AWGServerConfig) == 0 && len(node.XrayServerConfig) > 0) {
		return s.provisionXrayPeer(ctx, node, userID, strings.TrimSpace(in.InterfaceName), name, in)
	}

	routedCIDRs, err := vpn.ValidateRoutedCIDRs(in.RoutedCIDRs)
	if err != nil {
		return nil, err
	}
	ifaceName := strings.TrimSpace(in.InterfaceName)
	if ifaceName == "" {
		ifaceName = primaryAWGInterfaceName(node.AWGServerConfig)
	}
	devType := domain.DeviceStandard
	if in.DeviceType == domain.DeviceRouter {
		devType = domain.DeviceRouter
	}

	kp, err := vpn.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	psk, err := vpn.GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}

	awgParams, paramsRaw, err := s.resolveAWGParams(ctx, node, ifaceName)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(in.TunnelMode), "split") {
		splitCIDRs, sErr := s.resolveSplitTunnelCIDRs(ctx, node.ID, ifaceName, awgParams.SubnetPrefix, in.SplitCIDRs)
		if sErr != nil {
			return nil, sErr
		}
		awgParams.ClientAllowedIPs = splitCIDRs
	}
	// Serialize tunnel IP allocation + CreatePeer to prevent concurrent IP collisions (M-01).
	s.provisionMu.Lock()
	used, err := s.Store.ListUsedAllowedIPs(ctx, node.ID, ifaceName)
	if err != nil {
		s.provisionMu.Unlock()
		return nil, err
	}
	clientIP, err := vpn.AllocateClientIP(awgParams.SubnetPrefix, used)
	if err != nil {
		s.provisionMu.Unlock()
		return nil, err
	}

	var rawConf, vpnURI string
	if awgParams.EndpointHost != "" && awgParams.ListenPort > 0 && awgParams.ServerPublicKey != "" {
		rawConf, err = vpn.RenderClientConf(&awgParams, kp.PrivateKey, psk, clientIP, devType == domain.DeviceRouter)
		if err != nil {
			s.provisionMu.Unlock()
			return nil, err
		}
		vpnURI, err = vpn.BuildAmneziaVPNURI(&awgParams, rawConf, kp.PrivateKey, psk, clientIP, name)
		if err != nil {
			s.provisionMu.Unlock()
			return nil, err
		}
	}

	var exp *time.Time
	if in.ExpiryDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, in.ExpiryDays)
		exp = &t
	}
	protoProfile, paramsHash := vpn.NodeParamsHash(paramsRaw)
	peer := &domain.Peer{
		UserID:          userID,
		NodeID:          node.ID,
		InterfaceName:   ifaceName,
		Protocol:        domain.ProtocolAWG,
		ClientID:        kp.PublicKey,
		Name:            name,
		Status:          domain.PeerStatusProvisioning,
		Origin:          domain.PeerOriginManaged,
		DeviceType:      devType,
		PublicKey:       kp.PublicKey,
		PresharedKey:    psk,
		AllowedIPs:      clientIP,
		RoutedCIDRs:     routedCIDRs,
		VPNURI:          vpnURI,
		RawConf:         rawConf,
		ProtocolProfile: protoProfile,
		ParamsHash:      paramsHash,
		ExpiresAt:       exp,
	}
	if err := s.Store.CreatePeer(ctx, peer); err != nil {
		s.provisionMu.Unlock()
		return nil, err
	}
	s.provisionMu.Unlock()

	if gen, bErr := s.Store.BumpNodeGeneration(ctx, node.ID); bErr == nil {
		peer.PendingGeneration = gen
		_ = s.Store.UpdatePeer(ctx, peer)
	}

	contour := strings.TrimSpace(in.Contour)
	if contour == "" {
		contour = "web"
	}
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  in.ActorID,
		Contour:  contour,
		Action:   "create_peer",
		TargetID: peer.ID,
	})
	s.emit(&plugins.Event{
		Type:     "peer.created",
		NodeID:   node.ID,
		ActorID:  in.ActorID,
		TargetID: peer.ID,
		Message:  fmt.Sprintf("Peer %s provisioned on %s", peer.Name, node.Name),
	})

	return &ProvisionResult{
		Peer:          peer,
		VPNURI:        vpnURI,
		HasConf:       rawConf != "",
		HasDoubleDash: vpn.HasIOSDoubleDash(vpnURI),
		QRAllowed:     vpn.FitsSingleQR(vpnURI),
	}, nil
}
