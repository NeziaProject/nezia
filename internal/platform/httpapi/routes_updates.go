// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

var reErrAssetVer = regexp.MustCompile(`nezia(?:-agent)?_(\d+\.\d+\.\d+(?:-[A-Za-z0-9.]+)?)_`)

func (s *Server) handleSystemUpdates(w http.ResponseWriter, r *http.Request) {
	s.serveSystemUpdates(w, r, false)
}

func (s *Server) handleSystemUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	s.serveSystemUpdates(w, r, true)
}

func (s *Server) serveSystemUpdates(w http.ResponseWriter, r *http.Request, force bool) {
	checkEnabled := true
	if st, err := s.store.GetSetting(r.Context(), "update_check_enabled"); err == nil && st.Value == "false" {
		checkEnabled = false
	}

	var rel cachedRelease
	switch {
	case !checkEnabled:
		rel = cachedRelease{Status: "disabled"}
	case s.updates != nil:
		rel = s.updates.get(r.Context(), force)
	default:
		rel = cachedRelease{Status: "unreachable"}
	}

	s.fleet.ReconcileCompletedCPUpgrade(r.Context())
	curVer := buildinfo.Version
	cpAvail := rel.Status == "ok" && rel.TagName != "" && vpn.CompareSemVer(curVer, rel.TagName) < 0
	targetAgentVer := curVer
	if cpAvail {
		targetAgentVer = rel.TagName
	}

	std := vpn.DefaultProtocolStandard()
	nodes, _ := s.store.ListNodes(r.Context())
	allPeers, _, _ := s.store.ListPeers(r.Context(), &store.PeerFilter{Limit: 500})
	nodeRows := make([]map[string]any, 0, len(nodes))
	hasAction := cpAvail
	anyLegacy := false
	for i := range nodes {
		n := &nodes[i]
		ev := vpn.EvaluateNodeProtocol(n, &std)
		leg := s.fleet.InspectNodeLegacy(r.Context(), n, allPeers)
		staleCount := countStaleNodePeers(allPeers, n)
		agentOutdated := n.AgentVersion != "" && targetAgentVer != "" && targetAgentVer != "dev" &&
			vpn.CompareSemVer(n.AgentVersion, targetAgentVer) < 0
		if leg.HasLegacy {
			anyLegacy = true
			ev.Status = "legacy"
			if len(ev.Advice) == 0 {
				ev.Advice = append(ev.Advice, "UNSAFE legacy AWG < 3.1 active — high risk of IP/VDS blocking. Migrate peers to AWG 3.1+ Mode A and shut down legacy interface.")
			}
		}
		if agentOutdated || staleCount > 0 || leg.HasLegacy || ev.Status == "legacy" || ev.Status == "upgrade_recommended" {
			hasAction = true
		}
		var extra map[string]string
		var parsed vpn.AWGParams
		if len(n.AWGClientParams) > 0 && json.Unmarshal(n.AWGClientParams, &parsed) == nil {
			extra = parsed.ExtraParams
		}
		pendingUpgrade := ""
		if st, sErr := s.store.GetSetting(r.Context(), fleet.AgentUpgradeSettingKey(n.ID)); sErr == nil {
			pendingUpgrade = strings.TrimSpace(st.Value)
		}
		upgradeErr := ""
		if st, sErr := s.store.GetSetting(r.Context(), fleet.AgentUpgradeErrSettingKey(n.ID)); sErr == nil {
			upgradeErr = strings.TrimSpace(st.Value)
		}
		if upgradeErr != "" && isStaleOTAErrForVersion(upgradeErr, n.AgentVersion) {
			_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
				Key:   fleet.AgentUpgradeErrSettingKey(n.ID),
				Value: "",
			})
			upgradeErr = ""
		}
		agentCanOTA := n.AgentVersion != "" && vpn.CompareSemVer(n.AgentVersion, minAgentOTAVersion) >= 0
		nodeRows = append(nodeRows, map[string]any{
			"node_id":               n.ID,
			"node_name":             n.Name,
			"role":                  n.Role,
			"engine":                n.Engine,
			"agent_version":         n.AgentVersion,
			"agent_outdated":        agentOutdated,
			"agent_can_ota":         agentCanOTA,
			"agent_upgrade_pending": pendingUpgrade,
			"agent_upgrade_error":   upgradeErr,
			"target_agent_version":  targetAgentVer,
			"agent_upgrade_cmd":     manualAgentCmd,
			"protocol_mode":         ev.Mode,
			"kmod_version":          ev.KmodVersion,
			"protocol_status":       ev.Status,
			"protocol_advice":       ev.Advice,
			"protocol_upgrade_hint": ev.UpgradeHint,
			"stale_peers_count":     staleCount,
			"has_legacy":            leg.HasLegacy,
			"has_modern_target":     leg.HasModernTarget,
			"modern_interface":      leg.ModernInterface,
			"legacy_interfaces":     leg.LegacyInterfaces,
			"extra_params":          extra,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"check_enabled":     checkEnabled,
		"check_status":      rel.Status,
		"checked_at":        rel.CheckedAt,
		"has_action":        hasAction,
		"has_legacy":        anyLegacy,
		"control_plane":     s.buildCPUpdateSummary(r.Context(), &rel, curVer, cpAvail),
		"protocol_standard": std,
		"protocol_profiles": vpn.KnownProtocolProfiles(),
		"nodes":             nodeRows,
	})
}

func countStaleNodePeers(peers []domain.Peer, node *domain.Node) int {
	if node == nil {
		return 0
	}
	count := 0
	for i := range peers {
		p := &peers[i]
		if p.NodeID == node.ID && vpn.IsPeerConfigStale(p, node) {
			count++
		}
	}
	return count
}

func (s *Server) handlePatchNodeProtocol(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		MTU         *int              `json:"mtu"`
		ExtraParams map[string]string `json:"extra_params"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid protocol payload")
		return
	}

	var params vpn.AWGParams
	if len(node.AWGClientParams) > 0 {
		_ = json.Unmarshal(node.AWGClientParams, &params)
	}
	if req.MTU != nil {
		if *req.MTU < 1200 || *req.MTU > 1500 {
			writeError(w, http.StatusBadRequest, "mtu must be between 1200 and 1500")
			return
		}
		params.MTU = *req.MTU
	}
	if req.ExtraParams != nil {
		clean, vErr := vpn.SanitizeExtraParams(req.ExtraParams)
		if vErr != nil {
			writeDomainError(w, vErr)
			return
		}
		params.ExtraParams = clean
	}
	raw, err := json.Marshal(params)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	node.AWGClientParams = raw
	if err = s.store.UpdateNode(r.Context(), node); err != nil {
		writeDomainError(w, err)
		return
	}
	if ifaces, lErr := s.store.ListNodeInterfaces(r.Context(), node.ID); lErr == nil {
		for i := range ifaces {
			ni := &ifaces[i]
			if ni.Protocol != domain.ProtocolAWG || !ni.IsPrimary {
				continue
			}
			var niMap map[string]any
			if len(ni.ClientParams) > 0 && json.Unmarshal(ni.ClientParams, &niMap) == nil {
				if req.MTU != nil {
					niMap["mtu"] = params.MTU
				}
				if req.ExtraParams != nil {
					niMap["extra_params"] = params.ExtraParams
				}
				if updatedNI, mErr := json.Marshal(niMap); mErr == nil {
					ni.ClientParams = updatedNI
					_ = s.store.UpsertNodeInterface(r.Context(), ni)
				}
			}
		}
	}
	_, _ = s.store.BumpNodeGeneration(r.Context(), node.ID)
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Action: "update_node_protocol", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"node_id":      node.ID,
		"extra_params": params.ExtraParams,
		"mtu":          params.MTU,
	})
}
