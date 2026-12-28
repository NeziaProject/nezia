// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package delivery implements revocable /sub/<token> client config delivery
// with live L4 relay route switching and Amnis router JSON v2 payloads (ADR-0009/0010/0011).
package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// RouteOption describes one direct or Mode A L4 relay route exposed on /sub/<token>.
type RouteOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Region    string `json:"region,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	RelayHost string `json:"relay_host,omitempty"`
	RelayPort int    `json:"relay_port,omitempty"`
	IsDirect  bool   `json:"is_direct"`
	IsDefault bool   `json:"is_default"`
}

// Payload is the resolved /sub/<token> delivery artifact (JSON v2 & SSR HTML).
type Payload struct {
	SchemaVersion      string         `json:"schema_version"`
	DisplayName        string         `json:"display_name"`
	Protocol           string         `json:"protocol"`
	DeviceType         string         `json:"device_type"`
	Status             string         `json:"status"`
	Revision           string         `json:"revision"`
	VPNURI             string         `json:"vpn_uri"`
	ConfText           string         `json:"-"`
	HasConf            bool           `json:"has_conf"`
	Filename           string         `json:"filename"`
	HasDoubleDash      bool           `json:"has_double_dash"`
	QRAllowed          bool           `json:"qr_allowed"`
	SelectedRouteID    string         `json:"selected_route_id"`
	SelectedRouteLabel string         `json:"selected_route_label"`
	CascadeMode        string         `json:"cascade_mode"`
	Routes             []RouteOption  `json:"routes"`
	Amnis              *AmnisMetadata `json:"amnis,omitempty"`
	ExpiresAt          *time.Time     `json:"expires_at,omitempty"`
}

// Service manages revocable delivery tokens and route-rewritten artifacts.
type Service struct {
	Store store.Store
}

// IssueOrRotate revokes previous links for peerID and returns a fresh raw token once.
func (s *Service) IssueOrRotate(ctx context.Context, peerID, actorID string, ttlHours int) (rawToken string, tok *domain.DeliveryToken, err error) {
	if _, err = s.Store.GetPeerByID(ctx, peerID); err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	_, _ = s.Store.RevokeDeliveryTokensByPeer(ctx, peerID, now)

	rawToken, err = auth.RandomToken(32)
	if err != nil {
		return "", nil, err
	}
	var exp *time.Time
	if ttlHours > 0 {
		t := now.Add(time.Duration(ttlHours) * time.Hour)
		exp = &t
	}
	tok = &domain.DeliveryToken{
		PeerID:    peerID,
		TokenHash: auth.HashToken(rawToken),
		CreatedBy: actorID,
		ExpiresAt: exp,
		CreatedAt: now,
	}
	if createErr := s.Store.CreateDeliveryToken(ctx, tok); createErr != nil {
		return "", nil, createErr
	}
	return rawToken, tok, nil
}

// Resolve validates rawToken, updates access telemetry, and builds the route-rewritten Payload.
func (s *Service) Resolve(ctx context.Context, rawToken, relaySelector string, mode vpn.RelayURIMode) (*Payload, error) {
	tok, err := s.Store.GetDeliveryTokenByHash(ctx, auth.HashToken(rawToken))
	if err != nil {
		return nil, domain.ErrTokenExpired
	}
	now := time.Now().UTC()
	if tok.RevokedAt != nil || (tok.ExpiresAt != nil && now.After(*tok.ExpiresAt)) {
		return nil, domain.ErrTokenExpired
	}

	peer, err := s.Store.GetPeerByID(ctx, tok.PeerID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if peer.Status != domain.PeerStatusActive && peer.Status != domain.PeerStatusProvisioning {
		return nil, domain.ErrTokenExpired
	}
	// M-11: refuse delivery for expired peers even before background status sweep runs.
	if peer.ExpiresAt != nil && !peer.ExpiresAt.After(now) {
		return nil, domain.ErrTokenExpired
	}
	_ = s.Store.TouchDeliveryToken(ctx, tok.ID, now)

	if mode == "" {
		if peer.DeviceType == domain.DeviceRouter {
			mode = vpn.RelayModeCascade
		} else {
			mode = vpn.RelayModeUniversal
		}
	}

	var directEndpoint string
	if node, nErr := s.Store.GetNodeByID(ctx, peer.NodeID); nErr == nil {
		directEndpoint = strings.TrimSpace(node.Endpoint)
	}

	relays, _ := s.Store.ListRelays(ctx, peer.NodeID)
	routes := make([]RouteOption, 0, len(relays)+1)
	routes = append(routes, RouteOption{
		ID:       "direct",
		Label:    "Direct",
		Endpoint: directEndpoint,
		IsDirect: true,
	})

	wantProto := domain.RelayProtoUDP
	if peer.Protocol == domain.ProtocolXray {
		wantProto = domain.RelayProtoTCP
	}
	var selected *domain.RelayForward
	var revSeed strings.Builder
	for i := range relays {
		r := &relays[i]
		if !r.Enabled || (r.Protocol != "" && r.Protocol != wantProto) {
			continue
		}
		ep := net.JoinHostPort(strings.TrimSpace(r.ListenHost), strconv.Itoa(r.ListenPort))
		revSeed.WriteString("|")
		revSeed.WriteString(ep)
		routes = append(routes, RouteOption{
			ID:        r.ID,
			Label:     r.Label,
			Region:    r.Region,
			Endpoint:  ep,
			RelayHost: r.ListenHost,
			RelayPort: r.ListenPort,
			IsDefault: r.IsDefault,
		})
		if relaySelector == r.ID || (relaySelector == "" && r.IsDefault && selected == nil) {
			selected = r
		}
	}
	if relaySelector == "direct" {
		selected = nil
	}

	uri := peer.VPNURI
	conf := peer.RawConf
	selID, selLabel := "direct", "Direct"
	if selected != nil {
		selID, selLabel = selected.ID, selected.Label
		if uri != "" {
			rewritten, rwErr := vpn.ApplyRelayToVPNURI(uri, selected.ListenHost, selected.ListenPort, mode)
			if rwErr != nil {
				return nil, fmt.Errorf("apply relay route to vpn uri: %w", rwErr)
			}
			uri = rewritten
		}
		if conf != "" {
			conf = vpn.ApplyRelayToConf(conf, selected.ListenHost, selected.ListenPort)
		}
	}

	revSum := sha256.Sum256([]byte(uri + "|" + conf + "|" + selID + "|" + peer.RoutedCIDRs + revSeed.String()))
	filename := fmt.Sprintf("nezia-%s.conf", sanitizeFilename(peer.Name))
	return &Payload{
		SchemaVersion:      SchemaVersionV2,
		DisplayName:        peer.Name,
		Protocol:           string(peer.Protocol),
		DeviceType:         string(peer.DeviceType),
		Status:             string(peer.Status),
		Revision:           hex.EncodeToString(revSum[:8]),
		VPNURI:             uri,
		ConfText:           conf,
		HasConf:            conf != "",
		Filename:           filename,
		HasDoubleDash:      vpn.HasIOSDoubleDash(uri),
		QRAllowed:          vpn.FitsSingleQR(uri),
		SelectedRouteID:    selID,
		SelectedRouteLabel: selLabel,
		CascadeMode:        string(mode),
		Routes:             routes,
		Amnis:              buildAmnisMetadata(peer, routes, uri, selID),
		ExpiresAt:          tok.ExpiresAt,
	}, nil
}

func sanitizeFilename(name string) string {
	out := make([]byte, 0, len(name))
	for i := range len(name) {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			out = append(out, c)
		} else if c == ' ' {
			out = append(out, '-')
		}
	}
	if len(out) == 0 {
		return "vpn"
	}
	return string(out)
}
