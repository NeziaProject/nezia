// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/blueprint"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (s *Server) registerV12DXRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/fleet/doctor", s.requireAdmin(s.handleFleetDoctor))
	mux.HandleFunc("POST /api/v1/fleet/links", s.requireAdmin(s.handleCreateFleetLink))
	mux.HandleFunc("GET /api/v1/fleet/blueprints/presets", s.requireAdmin(s.handleBlueprintPresets))
	mux.HandleFunc("POST /api/v1/fleet/blueprints/plan", s.requireAdmin(s.handleBlueprintPlan))
	mux.HandleFunc("POST /api/v1/fleet/blueprints/apply", s.requireAdmin(s.handleBlueprintApply))
}

func (s *Server) handleFleetDoctor(w http.ResponseWriter, r *http.Request) {
	rep, err := s.fleet.RunFleetDoctor(r.Context(), buildinfo.Version)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleCreateFleetLink(w http.ResponseWriter, r *http.Request) {
	var req fleet.LinkInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid fleet link payload")
		return
	}
	req.ActorID = actorFrom(r.Context()).AdminID
	req.Contour = actorFrom(r.Context()).Contour
	res, err := s.fleet.CreateFleetLink(r.Context(), &req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleBlueprintPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"presets": blueprint.BuiltinPresets()})
}

type blueprintRequest struct {
	YAML      string               `json:"yaml,omitempty"`
	Blueprint *blueprint.Blueprint `json:"blueprint,omitempty"`
	Preset    string               `json:"preset,omitempty"`
	Node      string               `json:"node,omitempty"`
	ExitNode  string               `json:"exit_node,omitempty"`
	LANCIDR   string               `json:"lan_cidr,omitempty"`
	HomeIP    string               `json:"home_ip,omitempty"`
}

func decodeBlueprintRequest(r *http.Request) (*blueprint.Blueprint, error) {
	var req blueprintRequest
	if err := decodeJSON(r, &req); err != nil {
		return nil, fmt.Errorf("%w: invalid blueprint request", domain.ErrInvalidInput)
	}
	switch {
	case req.Blueprint != nil:
		return req.Blueprint, nil
	case strings.TrimSpace(req.YAML) != "":
		return blueprint.Parse([]byte(req.YAML))
	case strings.TrimSpace(req.Preset) != "":
		return blueprint.BuildPreset(req.Preset, req.Node, req.ExitNode, req.LANCIDR, req.HomeIP)
	default:
		return nil, fmt.Errorf("%w: provide yaml, blueprint, or preset", domain.ErrInvalidInput)
	}
}

func (s *Server) handleBlueprintPlan(w http.ResponseWriter, r *http.Request) {
	bp, err := decodeBlueprintRequest(r)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	eng := &blueprint.Engine{Store: s.store, Fleet: s.fleet}
	res, err := eng.Plan(r.Context(), bp)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBlueprintApply(w http.ResponseWriter, r *http.Request) {
	bp, err := decodeBlueprintRequest(r)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	eng := &blueprint.Engine{Store: s.store, Fleet: s.fleet}
	act := actorFrom(r.Context())
	res, err := eng.Apply(r.Context(), bp, act.AdminID, act.Contour)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: act.AdminID, Contour: act.Contour,
		Action: "blueprint_apply", TargetID: bp.Scenario,
	})
	writeJSON(w, http.StatusOK, res)
}
