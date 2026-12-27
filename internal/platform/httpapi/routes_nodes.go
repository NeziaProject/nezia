// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
)

const (
	severityInfo         = "info"
	keyDesiredGeneration = "desired_generation"
	keyPolicy            = "policy"
)

func (s *Server) registerNodeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/nodes", s.requireAdmin(s.handleListNodes))
	mux.HandleFunc("POST /api/v1/nodes/enrol", s.requireAdmin(s.handleEnrolNode))
	mux.HandleFunc("POST /api/v1/nodes/ssh/probe", s.requireAdmin(s.handleNodeSSHProbe))
	mux.HandleFunc("POST /api/v1/nodes/ssh/bootstrap", s.requireAdmin(s.handleNodeSSHBootstrap))
	mux.HandleFunc("GET /api/v1/nodes/{id}", s.requireAdmin(s.handleGetNode))
	mux.HandleFunc("PATCH /api/v1/nodes/{id}", s.requireAdmin(s.handlePatchNode))
	mux.HandleFunc("PATCH /api/v1/nodes/{id}/protocol", s.requireAdmin(s.handlePatchNodeProtocol))
	mux.HandleFunc("POST /api/v1/nodes/{id}/migrate-configs", s.requireAdmin(s.handleMigrateNodeConfigs))
	mux.HandleFunc("POST /api/v1/nodes/{id}/awg31-upgrade-script", s.requireAdmin(s.handleAWG31UpgradeScript))
	mux.HandleFunc("POST /api/v1/nodes/{id}/migrate-legacy", s.requireAdmin(s.handleMigrateLegacy))
	mux.HandleFunc("POST /api/v1/nodes/{id}/harden", s.requireAdmin(s.handleHardenNode))
	mux.HandleFunc("POST /api/v1/nodes/{id}/reconcile", s.requireAdmin(s.handleForceReconcile))
	mux.HandleFunc("POST /api/v1/nodes/{id}/upgrade-agent", s.requireAdmin(s.handleUpgradeNodeAgent))
	mux.HandleFunc("POST /api/v1/nodes/{id}/setup-awg", s.requireAdmin(s.handleSetupNodeAWG))
	mux.HandleFunc("POST /api/v1/nodes/{id}/harden-ssh", s.requireAdmin(s.handleHardenNodeSSH))
	mux.HandleFunc("POST /api/v1/nodes/{id}/rebind-cp", s.requireAdmin(s.handleRebindNodeCP))
	mux.HandleFunc("POST /api/v1/fleet/rebind-cp", s.requireAdmin(s.handleRebindFleetCP))
	mux.HandleFunc("PATCH /api/v1/nodes/{id}/interfaces/{name}", s.requireAdmin(s.handlePatchNodeInterface))
	mux.HandleFunc("GET /api/v1/nodes/{id}/mesh", s.requireAdmin(s.handleGetNodeMesh))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/mesh", s.requireAdmin(s.handlePutNodeMesh))
	s.registerFleetExtensionRoutes(mux)
	mux.HandleFunc("DELETE /api/v1/nodes/{id}", s.requireAdmin(s.handleDeleteNode))

	mux.HandleFunc("GET /api/v1/relays", s.requireAdmin(s.handleListRelays))
	mux.HandleFunc("POST /api/v1/relays", s.requireAdmin(s.handleCreateRelay))
	mux.HandleFunc("PATCH /api/v1/relays/{id}", s.requireAdmin(s.handlePatchRelay))
	mux.HandleFunc("DELETE /api/v1/relays/{id}", s.requireAdmin(s.handleDeleteRelay))
	mux.HandleFunc("POST /api/v1/relays/script", s.requireAdmin(s.handleRelayScript))
	mux.HandleFunc("POST /api/v1/relays/smart-entry/script", s.requireAdmin(s.handleSmartEntryScript))
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	cpNodeID := s.cpOTANodeID(r.Context())
	type nodeItem struct {
		domain.Node
		Interfaces     []domain.NodeInterface `json:"interfaces,omitempty"`
		IsControlPlane bool                   `json:"is_control_plane"`
		PeerCount      int                    `json:"peer_count"`
		AWGSetupError  string                 `json:"awg_setup_error,omitempty"`
	}
	out := make([]nodeItem, 0, len(nodes))
	for i := range nodes {
		ifaces, _ := s.store.ListNodeInterfaces(r.Context(), nodes[i].ID)
		_, pCount, _ := s.store.ListPeers(r.Context(), &store.PeerFilter{NodeID: nodes[i].ID, Limit: 1})
		var setupErr string
		if st, sErr := s.store.GetSetting(r.Context(), fleet.AWGSetupErrSettingKey(nodes[i].ID)); sErr == nil {
			setupErr = strings.TrimSpace(st.Value)
		}
		out = append(out, nodeItem{
			Node:           nodes[i],
			Interfaces:     ifaces,
			IsControlPlane: cpNodeID != "" && nodes[i].ID == cpNodeID,
			PeerCount:      pCount,
			AWGSetupError:  setupErr,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":             out,
		"default_agent_url": s.defaultAgentControlPlaneURL(),
	})
}

func (s *Server) handleEnrolNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Role        string `json:"role"`
		Engine      string `json:"engine"`
		Endpoint    string `json:"endpoint"`
		SafeMerge   bool   `json:"safe_merge"`
		RotateToken bool   `json:"rotate_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "node name required")
		return
	}
	rawTok, err := auth.RandomToken(32)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	if existing, getErr := s.store.GetNodeByName(r.Context(), name); getErr == nil {
		if !req.RotateToken {
			writeError(w, http.StatusConflict, "node already enrolled; pass rotate_token=true to rotate")
			return
		}
		existing.AgentTokenHash = auth.HashToken(rawTok)
		if err = s.store.UpdateNode(r.Context(), existing); err != nil {
			writeDomainError(w, err)
			return
		}
		_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "rotate_node_token", TargetID: existing.ID})
		writeJSON(w, http.StatusOK, map[string]any{"node": existing, "agent_token": rawTok})
		return
	}

	role := normalizeRole(req.Role)
	engine, safeMerge, errMsg := validateRoleEngine(role, req.Engine, req.SafeMerge)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	node := &domain.Node{
		Name:           name,
		Role:           role,
		Engine:         engine,
		SafeMerge:      safeMerge,
		Endpoint:       strings.TrimSpace(req.Endpoint),
		AgentTokenHash: auth.HashToken(rawTok),
	}
	if err = s.store.CreateNode(r.Context(), node); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "enrol_node", TargetID: node.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"node": node, "agent_token": rawTok})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	ifaces, _ := s.store.ListNodeInterfaces(r.Context(), node.ID)
	writeJSON(w, http.StatusOK, map[string]any{"node": node, "interfaces": ifaces})
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Name            *string `json:"name"`
		Endpoint        *string `json:"endpoint"`
		Status          *string `json:"status"`
		PollIntervalSec *int    `json:"poll_interval_sec"`
		SafeMerge       *bool   `json:"safe_merge"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name != nil {
		next := strings.TrimSpace(*req.Name)
		if next == "" {
			writeError(w, http.StatusBadRequest, "node name cannot be empty")
			return
		}
		if next != node.Name {
			if existing, gErr := s.store.GetNodeByName(r.Context(), next); gErr == nil && existing.ID != node.ID {
				writeError(w, http.StatusConflict, "node name already exists")
				return
			}
			node.Name = next
		}
	}
	endpointChanged := false
	safeMergeChanged := false
	if req.Endpoint != nil {
		nextEP := strings.TrimSpace(*req.Endpoint)
		endpointChanged = nextEP != node.Endpoint
		node.Endpoint = nextEP
	}
	if req.Status != nil {
		node.Status = domain.NodeStatus(*req.Status)
	}
	if req.PollIntervalSec != nil && *req.PollIntervalSec >= 10 && *req.PollIntervalSec <= 120 {
		node.PollIntervalSec = *req.PollIntervalSec
	}
	if req.SafeMerge != nil {
		safeMergeChanged = *req.SafeMerge != node.SafeMerge
		node.SafeMerge = *req.SafeMerge
	}
	if err = s.store.UpdateNode(r.Context(), node); err != nil {
		writeDomainError(w, err)
		return
	}
	s.bumpDependentsAfterNodePatch(r.Context(), node.ID, safeMergeChanged, endpointChanged)
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "update_node", TargetID: node.ID})
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleHardenNode(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if node.Engine == domain.EngineDocker {
		node.HardeningProfile = "docker-safe"
	} else {
		node.HardeningProfile = "enforce-d47"
	}
	if err = s.store.UpdateNode(r.Context(), node); err != nil {
		writeDomainError(w, err)
		return
	}
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "harden_queued",
		Message: fmt.Sprintf("Node %s hardening queued (%s, rev %d)", node.Name, node.HardeningProfile, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "harden_node", TargetID: node.ID})
	writeJSON(w, http.StatusOK, map[string]any{"hardening_profile": node.HardeningProfile, keyDesiredGeneration: gen})
}
