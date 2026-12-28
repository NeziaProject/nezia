// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) registerPeerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/client-apps", s.requireAdmin(s.handleClientApps))
	mux.HandleFunc("GET /api/v1/peers", s.requireAdmin(s.handleListPeers))
	mux.HandleFunc("POST /api/v1/peers", s.requireAdmin(s.handleCreatePeer))
	mux.HandleFunc("GET /api/v1/peers/{id}", s.requireAdmin(s.handleGetPeer))
	mux.HandleFunc("PATCH /api/v1/peers/{id}", s.requireAdmin(s.handlePatchPeer))
	mux.HandleFunc("POST /api/v1/peers/{id}/reissue", s.requireAdmin(s.handleReissuePeer))
	mux.HandleFunc("POST /api/v1/peers/{id}/transfer", s.requireAdmin(s.handleTransferPeer))
	mux.HandleFunc("DELETE /api/v1/peers/{id}", s.requireAdmin(s.handleDeletePeer))
	mux.HandleFunc("GET /api/v1/peers/{id}/conf", s.requireAdmin(s.handleDownloadPeerConf))
	mux.HandleFunc("GET /api/v1/peers/{id}/share", s.requireAdmin(s.handleGetPeerShare))
	mux.HandleFunc("POST /api/v1/peers/{id}/share", s.requireAdmin(s.handleIssuePeerShare))
	mux.HandleFunc("DELETE /api/v1/peers/{id}/share", s.requireAdmin(s.handleRevokePeerShare))
}

func (s *Server) handleListPeers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	peers, total, err := s.store.ListPeers(r.Context(), &store.PeerFilter{
		NodeID:        q.Get("node_id"),
		UserID:        q.Get("user_id"),
		InterfaceName: q.Get("interface_name"),
		Status:        domain.PeerStatus(q.Get("status")),
		Query:         q.Get("q"),
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	month := resolveTrafficMonth(q.Get("month"))
	if monthly, mErr := s.store.ListPeerMonthlyTraffic(r.Context(), month); mErr == nil {
		for i := range peers {
			if t, ok := monthly[peers[i].ID]; ok {
				peers[i].MonthRx = t.RxBytes
				peers[i].MonthTx = t.TxBytes
			}
		}
	}
	if nodes, nErr := s.store.ListNodes(r.Context()); nErr == nil {
		nodeByID := make(map[string]*domain.Node, len(nodes))
		for i := range nodes {
			nodeByID[nodes[i].ID] = &nodes[i]
		}
		for i := range peers {
			p := &peers[i]
			if node := nodeByID[p.NodeID]; node != nil {
				p.NodeName = node.Name
				if vpn.IsPeerConfigStale(p, node) {
					p.ConfigStale = true
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"peers": peers, "total": total, "month": month})
}

func resolveTrafficMonth(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 7 {
		if _, err := time.Parse("2006-01", s); err == nil {
			return s
		}
	}
	return time.Now().UTC().Format("2006-01")
}

func (s *Server) handleCreatePeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID         string `json:"user_id"`
		NodeID         string `json:"node_id"`
		InterfaceName  string `json:"interface_name"`
		Protocol       string `json:"protocol"` // awg | xray
		Name           string `json:"name"`
		DeviceType     string `json:"device_type"`  // standard | router (Amnis)
		RoutedCIDRs    string `json:"routed_cidrs"` // Optional LAN CIDRs for Amnis S2S
		TunnelMode     string `json:"tunnel_mode"`  // full | split (Roam)
		SplitCIDRs     string `json:"split_cidrs"`  // Optional explicit CIDRs for split mode
		ExpiryDays     int    `json:"expiry_days"`
		NotifyTelegram bool   `json:"notify_telegram"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || req.NodeID == "" {
		writeError(w, http.StatusBadRequest, "node_id and name are required")
		return
	}
	res, err := s.fleet.ProvisionPeer(r.Context(), &fleet.ProvisionInput{
		UserID:        req.UserID,
		NodeID:        req.NodeID,
		InterfaceName: req.InterfaceName,
		Protocol:      domain.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol))),
		Name:          name,
		DeviceType:    domain.DeviceType(req.DeviceType),
		RoutedCIDRs:   req.RoutedCIDRs,
		TunnelMode:    req.TunnelMode,
		SplitCIDRs:    req.SplitCIDRs,
		ExpiryDays:    req.ExpiryDays,
		ActorID:       actorFrom(r.Context()).AdminID,
		Contour:       contourWeb,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	notified := false
	if req.NotifyTelegram && s.onPeerDeliver != nil && res.Peer.UserID != "" {
		if u, uErr := s.store.GetUserByID(r.Context(), res.Peer.UserID); uErr == nil && u.TelegramID != nil {
			notified = true
			go s.onPeerDeliver(context.WithoutCancel(r.Context()), res.Peer, u)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"peer":            res.Peer,
		"vpn_uri":         res.VPNURI,
		"has_conf":        res.HasConf,
		"has_double_dash": res.HasDoubleDash,
		"qr_allowed":      res.QRAllowed,
		"notified":        notified,
	})
}
