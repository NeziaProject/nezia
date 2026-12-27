// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/ulm"
	"github.com/NeziaProject/nezia/internal/dataplane/smartentry"
)

const maxULMPreviewBytes = 4 * 1024 * 1024 // 4 MiB preview cap

func (s *Server) handleGetSmartEntryCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"catalog": ulm.BuiltinCatalog(),
	})
}

func (s *Server) handleGetNodeSmartEntry(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	pol := s.fleet.GetSmartEntryPolicy(r.Context(), node.ID)
	if pol == nil {
		pol = fleet.DefaultSmartEntryPolicy()
		if ifaces, iErr := s.store.ListNodeInterfaces(r.Context(), node.ID); iErr == nil {
			for i := range ifaces {
				if ifaces[i].Protocol == domain.ProtocolAWG {
					pol.ClientIfaces = append(pol.ClientIfaces, ifaces[i].Name)
				}
			}
		}
	}
	status := s.fleet.GetSmartEntryStatus(r.Context(), node.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy: pol,
		"status":  status,
	})
}

func (s *Server) handlePutNodeSmartEntry(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var pol fleet.SmartEntryPolicy
	if err = decodeJSON(r, &pol); err != nil {
		writeError(w, http.StatusBadRequest, "invalid smart-entry policy payload")
		return
	}
	clean, gen, err := s.fleet.SaveSmartEntryPolicy(r.Context(), node.ID, &pol)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "smartentry_updated",
		Message: fmt.Sprintf("Node %s Smart Entry updated (enabled=%v, lists=%d, ext=%d, rev %d)",
			node.Name, clean.Enabled, len(clean.EnabledLists), len(clean.ExternalLists), gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "update_smart_entry", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy:            clean,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleSyncNodeSmartEntry(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	pol := s.fleet.GetSmartEntryPolicy(r.Context(), node.ID)
	if pol == nil {
		pol = fleet.DefaultSmartEntryPolicy()
	}
	pol.SyncNonce = uuid.NewString()
	clean, gen, err := s.fleet.SaveSmartEntryPolicy(r.Context(), node.ID, pol)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"sync_nonce":         clean.SyncNonce,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleProbeNodeSmartEntry(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Domain string `json:"domain"`
	}
	if err = decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Domain) == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	norm := ulm.NewNormalizer()
	val, ctype := norm.ProcessLine(req.Domain)
	if val == "" {
		writeError(w, http.StatusBadRequest, "enter a valid domain name or IPv4 address")
		return
	}
	pol := s.fleet.GetSmartEntryPolicy(r.Context(), node.ID)
	if pol == nil {
		pol = fleet.DefaultSmartEntryPolicy()
	}
	// Check custom rules immediately without fetching external mirrors.
	comp, err := ulm.Compile(r.Context(), nil, pol.CustomVPN, pol.CustomBypass)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	route := "direct"
	matchedList := ""
	if ctype == ulm.TypeDomain || ctype == ulm.TypeAdBlock {
		if rid, src, ok := comp.Engine.MatchWithSource(val); ok {
			matchedList = src
			if rid == ulm.RouteVPN {
				route = "vpn"
			} else {
				route = "bypass"
			}
		}
	}
	// Also inspect recent DNS query events reported by the agent for live list matches.
	if matchedList == "" {
		if st := s.fleet.GetSmartEntryStatus(r.Context(), node.ID); st != nil && len(st.RecentQueries) > 0 {
			var recent []struct {
				Domain string   `json:"domain"`
				Route  string   `json:"route"`
				List   string   `json:"list"`
				IPs    []string `json:"ips"`
			}
			if decodeErr := json.Unmarshal(st.RecentQueries, &recent); decodeErr == nil {
				for _, item := range slices.Backward(recent) {
					if strings.EqualFold(item.Domain, val) {
						route = item.Route
						matchedList = item.List
						break
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"input":   val,
		"route":   route,
		"list":    matchedList,
		"enabled": pol.Enabled,
	})
}

func (s *Server) handleULMPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Content string `json:"content"`
		Name    string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid preview request body")
		return
	}
	if strings.TrimSpace(req.Content) != "" {
		if len(req.Content) > maxULMPreviewBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "content exceeds 4 MiB preview cap")
			return
		}
		label := strings.TrimSpace(req.Name)
		if label == "" {
			label = "inline"
		}
		prev, err := ulm.PreviewText(r.Context(), label, req.Content)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, prev)
		return
	}
	if strings.TrimSpace(req.URL) == "" {
		writeError(w, http.StatusBadRequest, "url or content is required")
		return
	}
	normURL, err := ulm.ValidateExternalURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cli := smartentry.NewSafeHTTPClient(0)
	hreq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, normURL, http.NoBody)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hreq.Header.Set("User-Agent", "Nezia-ULM-Preview/2.0")
	res, err := cli.Do(hreq)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("fetch failed: %v", err))
		return
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("remote server returned HTTP %d", res.StatusCode))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxULMPreviewBytes+1))
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("read body: %v", err))
		return
	}
	if len(raw) > maxULMPreviewBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "list exceeds 4 MiB preview cap")
		return
	}
	prev, err := ulm.PreviewText(r.Context(), normURL, string(raw))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}
