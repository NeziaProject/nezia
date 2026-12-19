// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func (s *Server) registerAgentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /agent/v1/register", s.requireNode(s.handleAgentRegister))
	mux.HandleFunc("GET /agent/v1/desired-state", s.requireNode(s.handleAgentDesiredState))
	mux.HandleFunc("POST /agent/v1/report", s.requireNode(s.handleAgentReport))
}

func (s *Server) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	node := nodeFrom(r.Context())
	var req fleet.RegisterInput
	if err := decodeAgentJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid register payload")
		return
	}
	if _, err := s.fleet.HandleRegister(r.Context(), node, &req); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id":       node.Name,
		"poll_interval": node.PollIntervalSec,
	})
}

func (s *Server) handleAgentDesiredState(w http.ResponseWriter, r *http.Request) {
	node := nodeFrom(r.Context())
	ds, etag, err := s.fleet.BuildDesiredState(r.Context(), node)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

func (s *Server) handleAgentReport(w http.ResponseWriter, r *http.Request) {
	node := nodeFrom(r.Context())
	var rep fleet.ReportInput
	if err := decodeAgentJSON(r, &rep); err != nil {
		writeError(w, http.StatusBadRequest, "invalid report payload")
		return
	}
	if err := s.fleet.HandleReport(r.Context(), node, &rep); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// decodeAgentJSON allows unknown fields for forward/backward compatibility with v1 & v2 agents.
func decodeAgentJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes))
	return dec.Decode(dst)
}

func etagMatches(ifNoneMatch, etag string) bool {
	inm := strings.Trim(strings.TrimSpace(ifNoneMatch), `"`)
	cur := strings.Trim(strings.TrimSpace(etag), `"`)
	return inm != "" && inm == cur
}
