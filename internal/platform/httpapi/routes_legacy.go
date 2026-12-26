// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) handleAWG31UpgradeScript(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.GetNodeByID(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Mode                   string `json:"mode"` // parallel | inplace
		Engine                 string `json:"engine"`
		UpgradeKernelAndReboot bool   `json:"upgrade_kernel_and_reboot"`
		InterfaceName          string `json:"interface_name"`
		ListenPort             int    `json:"listen_port"`
		SubnetPrefix           string `json:"subnet_prefix"`
		I1                     string `json:"i1"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid upgrade plan payload")
		return
	}
	plan, err := vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
		Mode:                   req.Mode,
		Engine:                 req.Engine,
		InterfaceName:          req.InterfaceName,
		ListenPort:             req.ListenPort,
		SubnetPrefix:           req.SubnetPrefix,
		I1:                     req.I1,
		UpgradeKernelAndReboot: req.UpgradeKernelAndReboot,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleMigrateLegacy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LegacyInterface string `json:"legacy_interface"`
		DisableLegacy   bool   `json:"disable_legacy"`
		NotifyTelegram  bool   `json:"notify_telegram"`
	}
	_ = decodeJSON(r, &req)
	sum, notifyPeers, notifyUsers, err := s.fleet.MigrateLegacyPeers(
		r.Context(),
		r.PathValue("id"),
		strings.TrimSpace(req.LegacyInterface),
		req.DisableLegacy,
		actorFrom(r.Context()).AdminID,
		contourWeb,
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if req.NotifyTelegram && s.onPeerDeliver != nil && len(notifyPeers) > 0 {
		notifiedByPeer := make(map[string]bool, len(notifyPeers))
		for i := range notifyPeers {
			if i < len(notifyUsers) && notifyUsers[i] != nil && notifyUsers[i].TelegramID != nil {
				p := notifyPeers[i]
				u := notifyUsers[i]
				notifiedByPeer[p.ID] = true
				go s.onPeerDeliver(context.WithoutCancel(r.Context()), p, u)
			}
		}
		for i := range sum.Deliveries {
			if notifiedByPeer[sum.Deliveries[i].PeerID] {
				sum.Deliveries[i].Notified = true
			}
		}
	}
	writeJSON(w, http.StatusOK, sum)
}
