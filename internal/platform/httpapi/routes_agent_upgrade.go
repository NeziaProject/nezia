// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	minAgentOTAVersion = "v1.3.0"
	manualAgentCmd     = "curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | sudo bash -s -- --agent-only && sudo systemctl restart nezia-agent.service"
)

var reUpgradeTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[A-Za-z0-9.]+)?$`)

func (s *Server) handleUpgradeNodeAgent(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		Version string `json:"version"`
	}
	if r.ContentLength > 0 {
		if err = decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid upgrade payload")
			return
		}
	}
	target := strings.TrimSpace(req.Version)
	if target == "" {
		target = strings.TrimSpace(buildinfo.Version)
		if s.updates != nil {
			rel := s.updates.get(r.Context(), false)
			if rel.Status == "ok" && rel.TagName != "" && (target == "" || target == "dev" || vpn.CompareSemVer(target, rel.TagName) < 0) {
				target = rel.TagName
			}
		}
	}
	if target != "" && !strings.HasPrefix(target, "v") {
		target = "v" + target
	}
	if !reUpgradeTag.MatchString(target) {
		writeError(w, http.StatusBadRequest, "valid target release version (vX.Y.Z) is required")
		return
	}
	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.AgentUpgradeSettingKey(node.ID),
		Value: target,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: "info", Kind: "agent_upgrade_queued",
		Message: fmt.Sprintf("Node %s agent upgrade queued to %s (rev %d)", node.Name, target, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "upgrade_node_agent", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id":            node.ID,
		"target_version":     target,
		"desired_generation": gen,
	})
}
