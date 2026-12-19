// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/transit"
)

func (s *Server) handleListRelays(w http.ResponseWriter, r *http.Request) {
	relays, err := s.store.ListRelays(r.Context(), r.URL.Query().Get("target_node_id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"relays": relays})
}

func (s *Server) handleCreateRelay(w http.ResponseWriter, r *http.Request) {
	var req domain.RelayForward
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.TargetNodeID == "" || req.ListenHost == "" || req.ListenPort < 1 || req.TargetPort < 1 {
		writeError(w, http.StatusBadRequest, "missing required relay fields")
		return
	}
	req.Enabled = true
	if err := s.store.CreateRelay(r.Context(), &req); err != nil {
		writeDomainError(w, err)
		return
	}
	if req.RelayNodeID != nil && *req.RelayNodeID != "" {
		_, _ = s.store.BumpNodeGeneration(r.Context(), *req.RelayNodeID)
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handlePatchRelay(w http.ResponseWriter, r *http.Request) {
	relay, err := s.store.GetRelayByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Label     *string `json:"label"`
		Region    *string `json:"region"`
		IsDefault *bool   `json:"is_default"`
		Enabled   *bool   `json:"enabled"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Label != nil {
		relay.Label = *req.Label
	}
	if req.Region != nil {
		relay.Region = *req.Region
	}
	if req.IsDefault != nil {
		relay.IsDefault = *req.IsDefault
	}
	if req.Enabled != nil {
		relay.Enabled = *req.Enabled
	}
	if err = s.store.UpdateRelay(r.Context(), relay); err != nil {
		writeDomainError(w, err)
		return
	}
	if relay.RelayNodeID != nil && *relay.RelayNodeID != "" {
		_, _ = s.store.BumpNodeGeneration(r.Context(), *relay.RelayNodeID)
	}
	writeJSON(w, http.StatusOK, relay)
}

func (s *Server) handleDeleteRelay(w http.ResponseWriter, r *http.Request) {
	relay, err := s.store.GetRelayByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if err = s.store.DeleteRelay(r.Context(), relay.ID); err != nil {
		writeDomainError(w, err)
		return
	}
	if relay.RelayNodeID != nil && *relay.RelayNodeID != "" {
		_, _ = s.store.BumpNodeGeneration(r.Context(), *relay.RelayNodeID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRelayScript(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Protocol   string `json:"protocol"`
		ListenPort int    `json:"listen_port"`
		TargetHost string `json:"target_host"`
		TargetPort int    `json:"target_port"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	script, err := transit.RenderUnmanagedRelayScript(req.Protocol, req.ListenPort, req.TargetHost, req.TargetPort)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"script": script, "ulm_feed_url": transit.AmnisULMFeedURL})
}

func (s *Server) handleSmartEntryScript(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExitHost    string   `json:"exit_host"`
		ExitPort    int      `json:"exit_port"`
		FeedBaseURL string   `json:"feed_base_url"`
		ListIDs     []string `json:"list_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	script, err := transit.RenderSmartEntryULMScript(&transit.SmartEntryConfig{
		ExitHost:    req.ExitHost,
		ExitPort:    req.ExitPort,
		FeedBaseURL: req.FeedBaseURL,
		ListIDs:     req.ListIDs,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	lists := req.ListIDs
	if len(lists) == 0 {
		lists = transit.DefaultULMListIDs
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"script":       script,
		"ulm_feed_url": transit.AmnisULMFeedURL,
		"lists":        lists,
	})
}
