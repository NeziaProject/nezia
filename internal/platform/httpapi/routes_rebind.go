// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

type rebindCPRequest struct {
	NewURL         string   `json:"new_url"`
	NewToken       string   `json:"new_token,omitempty"`
	CACertPEM      string   `json:"ca_cert_pem,omitempty"`
	ClientCertPEM  string   `json:"client_cert_pem,omitempty"`
	ClientKeyPEM   string   `json:"client_key_pem,omitempty"`
	NodeIDs        []string `json:"node_ids,omitempty"`
	ExcludeNodeIDs []string `json:"exclude_node_ids,omitempty"`
}

func (s *Server) handleRebindNodeCP(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req rebindCPRequest
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid rebind-cp payload")
		return
	}
	cleanURL, err := fleet.ValidateRebindURL(req.NewURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	gen, reqID, err := s.queueNodeRebindCP(r, node, cleanURL, &req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"node_id":            node.ID,
		"request_id":         reqID,
		"new_url":            cleanURL,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleRebindFleetCP(w http.ResponseWriter, r *http.Request) {
	var req rebindCPRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid fleet rebind-cp payload")
		return
	}
	cleanURL, err := fleet.ValidateRebindURL(req.NewURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	nodes, err := s.store.ListNodes(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}

	cpNodeID := s.cpOTANodeID(r.Context())
	includeSet := toStringSet(req.NodeIDs)
	excludeSet := toStringSet(req.ExcludeNodeIDs)

	type queuedItem struct {
		NodeID            string `json:"node_id"`
		Name              string `json:"name"`
		RequestID         string `json:"request_id"`
		DesiredGeneration int64  `json:"desired_generation"`
	}
	queued := make([]queuedItem, 0)
	skipped := make([]string, 0)

	for i := range nodes {
		n := &nodes[i]
		if len(includeSet) > 0 && !includeSet[n.ID] {
			continue
		}
		if excludeSet[n.ID] || (cpNodeID != "" && n.ID == cpNodeID && !includeSet[n.ID]) {
			skipped = append(skipped, n.Name)
			continue
		}
		gen, reqID, qErr := s.queueNodeRebindCP(r, n, cleanURL, &req)
		if qErr != nil {
			writeDomainError(w, qErr)
			return
		}
		queued = append(queued, queuedItem{
			NodeID:            n.ID,
			Name:              n.Name,
			RequestID:         reqID,
			DesiredGeneration: gen,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"new_url": cleanURL,
		"queued":  queued,
		"skipped": skipped,
	})
}

func (s *Server) queueNodeRebindCP(r *http.Request, node *domain.Node, cleanURL string, req *rebindCPRequest) (gen int64, reqID string, err error) {
	ctx := r.Context()
	reqID = uuid.NewString()
	spec := &fleet.RebindCPSpec{
		RequestID:     reqID,
		NewURL:        cleanURL,
		NewToken:      strings.TrimSpace(req.NewToken),
		CACertPEM:     strings.TrimSpace(req.CACertPEM),
		ClientCertPEM: strings.TrimSpace(req.ClientCertPEM),
		ClientKeyPEM:  strings.TrimSpace(req.ClientKeyPEM),
		TargetGen:     node.DesiredGeneration + 1,
	}
	if saveErr := s.fleet.SaveRebindCP(ctx, node.ID, spec); saveErr != nil {
		return 0, "", saveErr
	}
	gen, err = s.store.BumpNodeGeneration(ctx, node.ID)
	if err != nil {
		return 0, "", err
	}
	if gen != spec.TargetGen {
		spec.TargetGen = gen
		_ = s.fleet.SaveRebindCP(ctx, node.ID, spec)
	}
	_ = s.store.InsertFleetEvent(ctx, &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "rebind_cp_queued",
		Message: fmt.Sprintf("Node %s queued for Zero-SSH Control Plane migration to %s (rev %d)", node.Name, cleanURL, gen),
	})
	_ = s.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  actorFrom(ctx).AdminID,
		Contour:  actorFrom(ctx).Contour,
		Action:   "rebind_cp",
		TargetID: node.ID,
	})
	return gen, reqID, nil
}

func toStringSet(in []string) map[string]bool {
	out := make(map[string]bool, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out[t] = true
		}
	}
	return out
}
