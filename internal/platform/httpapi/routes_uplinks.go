// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (s *Server) registerFleetExtensionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/nodes/{id}/uplinks", s.requireAdmin(s.handleGetNodeUplinks))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/uplinks", s.requireAdmin(s.handlePutNodeUplinks))
	mux.HandleFunc("POST /api/v1/nodes/{id}/uplinks/link", s.requireAdmin(s.handleLinkNodeUplink))
	mux.HandleFunc("POST /api/v1/nodes/{id}/uplinks/switch", s.requireAdmin(s.handleSwitchNodeUplink))
	mux.HandleFunc("GET /api/v1/smart-entry/catalog", s.requireAdmin(s.handleGetSmartEntryCatalog))
	mux.HandleFunc("GET /api/v1/nodes/{id}/smart-entry", s.requireAdmin(s.handleGetNodeSmartEntry))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/smart-entry", s.requireAdmin(s.handlePutNodeSmartEntry))
	mux.HandleFunc("POST /api/v1/nodes/{id}/smart-entry/sync", s.requireAdmin(s.handleSyncNodeSmartEntry))
	mux.HandleFunc("POST /api/v1/nodes/{id}/smart-entry/probe", s.requireAdmin(s.handleProbeNodeSmartEntry))
	mux.HandleFunc("POST /api/v1/tools/ulm-preview", s.requireAdmin(s.handleULMPreview))
	s.registerV12DXRoutes(mux)
}

func (s *Server) handleGetNodeUplinks(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	pol := s.fleet.GetUplinksPolicy(r.Context(), node.ID)
	if pol == nil {
		pol, _ = fleet.NormalizeUplinksPolicy(nil)
	}
	rep := s.fleet.GetUplinksReport(r.Context(), node.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy: pol,
		"status":  rep,
	})
}

func (s *Server) handlePutNodeUplinks(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var pol fleet.UplinksPolicy
	if err = decodeJSON(r, &pol); err != nil {
		writeError(w, http.StatusBadRequest, "invalid uplinks policy payload")
		return
	}
	clean, gen, err := s.fleet.SaveUplinksPolicy(r.Context(), node.ID, &pol)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "uplinks_updated",
		Message: fmt.Sprintf("Node %s uplinks updated (%d uplinks, mode=%s, rev %d)", node.Name, len(clean.Uplinks), clean.Mode, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "update_node_uplinks", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy:            clean,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleLinkNodeUplink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExitNodeID    string `json:"exit_node_id"`
		ExitIfaceName string `json:"exit_iface_name"`
		UplinkName    string `json:"uplink_name"`
		Priority      int    `json:"priority"`
		HealthTarget  string `json:"health_target"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid link uplink payload")
		return
	}
	res, err := s.fleet.LinkExitNode(r.Context(), &fleet.LinkExitInput{
		EntryNodeID:   r.PathValue("id"),
		ExitNodeID:    strings.TrimSpace(req.ExitNodeID),
		ExitIfaceName: strings.TrimSpace(req.ExitIfaceName),
		UplinkName:    strings.TrimSpace(req.UplinkName),
		Priority:      req.Priority,
		HealthTarget:  strings.TrimSpace(req.HealthTarget),
		ActorID:       actorFrom(r.Context()).AdminID,
		Contour:       actorFrom(r.Context()).Contour,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleSwitchNodeUplink(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Mode   string `json:"mode"`   // "auto" | "manual"
		Active string `json:"active"` // uplink name when mode == "manual"
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid uplink switch payload")
		return
	}
	pol := s.fleet.GetUplinksPolicy(r.Context(), node.ID)
	if pol == nil || len(pol.Uplinks) == 0 {
		writeError(w, http.StatusBadRequest, "no uplinks configured on this node")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Active) != "" {
			mode = "manual"
		} else {
			mode = "auto"
		}
	}
	if mode != "auto" && mode != "manual" {
		writeError(w, http.StatusBadRequest, "mode must be auto or manual")
		return
	}
	active := strings.TrimSpace(req.Active)
	if mode == "manual" {
		found := false
		for i := range pol.Uplinks {
			if pol.Uplinks[i].Name == active {
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown uplink %q", active))
			return
		}
		pol.ManualActive = active
	} else {
		pol.ManualActive = ""
	}
	pol.Mode = mode
	clean, gen, err := s.fleet.SaveUplinksPolicy(r.Context(), node.ID, pol)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "switch_node_uplink", TargetID: node.ID + ":" + mode + ":" + active,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy:            clean,
		keyDesiredGeneration: gen,
	})
}
