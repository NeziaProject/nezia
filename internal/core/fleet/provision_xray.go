// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Service) provisionXrayPeer(ctx context.Context, node *domain.Node, userID, ifaceName, name string, in *ProvisionInput) (*ProvisionResult, error) {
	if len(node.XrayServerConfig) == 0 {
		return nil, fmt.Errorf("%w: node has no Xray server configuration", domain.ErrInvalidInput)
	}
	var xp vpn.XrayClientParams
	if err := json.Unmarshal(node.XrayServerConfig, &xp); err != nil {
		return nil, fmt.Errorf("%w: invalid node xray_server_config", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(xp.EndpointHost) == "" {
		xp.EndpointHost = extractHost(node.Endpoint)
	}
	uuid, err := vpn.GenerateUUIDv4()
	if err != nil {
		return nil, err
	}
	var vlessURI string
	if xp.EndpointHost != "" && xp.ListenPort > 0 {
		vlessURI, err = vpn.BuildVLESSRealityURI(&xp, uuid, name)
		if err != nil {
			return nil, err
		}
	}
	if ifaceName == "" || ifaceName == "awg0" {
		if xp.Container != "" {
			ifaceName = xp.Container
		} else {
			ifaceName = "amnezia-xray"
		}
	}
	gen, err := s.Store.BumpNodeGeneration(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	var exp *time.Time
	if in.ExpiryDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, in.ExpiryDays)
		exp = &t
	}
	peer := &domain.Peer{
		UserID:            userID,
		NodeID:            node.ID,
		InterfaceName:     ifaceName,
		Protocol:          domain.ProtocolXray,
		ClientID:          uuid,
		Name:              name,
		Status:            domain.PeerStatusProvisioning,
		Origin:            domain.PeerOriginManaged,
		DeviceType:        domain.DeviceStandard,
		PublicKey:         uuid,
		VPNURI:            vlessURI,
		PendingGeneration: gen,
		ProtocolProfile:   "xray-reality",
		ExpiresAt:         exp,
	}
	if err := s.Store.CreatePeer(ctx, peer); err != nil {
		return nil, err
	}
	contour := strings.TrimSpace(in.Contour)
	if contour == "" {
		contour = "web"
	}
	_ = s.Store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: in.ActorID, Contour: contour, Action: "create_peer", TargetID: peer.ID,
	})
	s.emit(&plugins.Event{
		Type: "peer.created", NodeID: node.ID, ActorID: in.ActorID, TargetID: peer.ID,
		Message: fmt.Sprintf("Xray peer %s provisioned on %s", peer.Name, node.Name),
	})
	return &ProvisionResult{
		Peer:          peer,
		VPNURI:        vlessURI,
		HasConf:       false,
		HasDoubleDash: false,
		QRAllowed:     vpn.FitsSingleQR(vlessURI),
	}, nil
}
