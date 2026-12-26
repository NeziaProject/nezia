// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) handleUpgradeControlPlane(w http.ResponseWriter, r *http.Request) {
	cpNodeID := ""
	if st, err := s.store.GetSetting(r.Context(), fleet.SettingCPOTANodeID); err == nil && st != nil {
		cpNodeID = strings.TrimSpace(st.Value)
	}
	if cpNodeID == "" {
		writeError(w, http.StatusConflict, "no local privileged agent with cp-ota capability registered; run `sudo nezia update` over SSH")
		return
	}
	node, err := s.store.GetNodeByID(r.Context(), cpNodeID)
	if err != nil {
		writeError(w, http.StatusConflict, "local cp-ota agent node not found; run `sudo nezia update` over SSH")
		return
	}
	if node.Status == domain.NodeStatusOffline {
		writeError(w, http.StatusConflict, fmt.Sprintf("local cp-ota agent (%s) is offline", node.Name))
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
	if target == "" && s.updates != nil {
		rel := s.updates.get(r.Context(), false)
		if rel.Status == "ok" && rel.TagName != "" {
			target = rel.TagName
		}
	}
	if target != "" && !strings.HasPrefix(target, "v") {
		target = "v" + target
	}
	if !reUpgradeTag.MatchString(target) {
		writeError(w, http.StatusBadRequest, "valid target release version (vX.Y.Z) is required")
		return
	}
	cur := strings.TrimSpace(buildinfo.Version)
	if cur != "" && cur != "dev" && vpn.CompareSemVer(cur, target) >= 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("Control Plane is already at %s (>= %s)", cur, target))
		return
	}

	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.SettingCPUpgradeTarget,
		Value: target,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.SettingCPUpgradeError,
		Value: "",
	})
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "cp_upgrade_queued",
		Message: fmt.Sprintf("Control Plane OTA queued to %s via local agent %s (rev %d)", target, node.Name, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "upgrade_control_plane", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id":            node.ID,
		"node_name":          node.Name,
		"target_version":     target,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) buildCPUpdateSummary(ctx context.Context, rel *cachedRelease, curVer string, cpAvail bool) map[string]any {
	cpOTANodeID := ""
	if st, err := s.store.GetSetting(ctx, fleet.SettingCPOTANodeID); err == nil && st != nil {
		cpOTANodeID = strings.TrimSpace(st.Value)
	}
	cpUpgradePending := ""
	if st, err := s.store.GetSetting(ctx, fleet.SettingCPUpgradeTarget); err == nil && st != nil {
		cpUpgradePending = strings.TrimSpace(st.Value)
	}
	cpUpgradeErr := ""
	if st, err := s.store.GetSetting(ctx, fleet.SettingCPUpgradeError); err == nil && st != nil {
		cpUpgradeErr = strings.TrimSpace(st.Value)
	}
	if cpUpgradeErr != "" && isStaleOTAErrForVersion(cpUpgradeErr, curVer) {
		_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.SettingCPUpgradeError, Value: ""})
		cpUpgradeErr = ""
	}
	cpCanOTA := false
	cpOTANodeName := ""
	if cpOTANodeID != "" {
		if cpNode, err := s.store.GetNodeByID(ctx, cpOTANodeID); err == nil && cpNode != nil {
			cpOTANodeName = cpNode.Name
			cpCanOTA = cpNode.Status != domain.NodeStatusOffline
		}
	}
	return map[string]any{
		"current_version":  curVer,
		"latest_version":   rel.TagName,
		"update_available": cpAvail,
		"can_ota":          cpCanOTA,
		"ota_node_name":    cpOTANodeName,
		"upgrade_pending":  cpUpgradePending,
		"upgrade_error":    cpUpgradeErr,
		"release_url":      rel.HTMLURL,
		"published_at":     rel.PublishedAt,
		"notes":            rel.Notes,
		"upgrade_cmd":      "sudo nezia update",
	}
}

func isStaleOTAErrForVersion(errText, curVersion string) bool {
	cur := strings.TrimSpace(curVersion)
	if cur == "" || cur == "dev" {
		return false
	}
	m := reErrAssetVer.FindStringSubmatch(errText)
	if len(m) != 2 {
		return false
	}
	return vpn.CompareSemVer(cur, "v"+m[1]) >= 0
}

func (s *Server) cpOTANodeID(ctx context.Context) string {
	if st, err := s.store.GetSetting(ctx, fleet.SettingCPOTANodeID); err == nil && st != nil {
		return strings.TrimSpace(st.Value)
	}
	return ""
}

func (s *Server) defaultAgentControlPlaneURL() string {
	if mtls := strings.TrimSpace(s.cfg.MTLSAddr); mtls != "" {
		host, port, err := net.SplitHostPort(mtls)
		if err == nil && port != "" {
			if host != "" && host != "0.0.0.0" && host != "::" {
				return "https://" + net.JoinHostPort(host, port)
			}
			if pub := strings.TrimSpace(s.cfg.PublicDomain); pub != "" {
				return "https://" + net.JoinHostPort(pub, port)
			}
		}
	}
	if pub := strings.TrimSpace(s.cfg.PublicDomain); pub != "" && !s.cfg.PublicSubOnly {
		return "https://" + pub
	}
	return ""
}

func (s *Server) publishCPInstanceID() func() {
	if s.fleet == nil || s.fleet.CPInstanceID == "" {
		return func() {}
	}
	payload := []byte(s.fleet.CPInstanceID + "\n")
	var written []string
	candidates := []string{"/run/nezia/cp.id"}
	if dir := strings.TrimSpace(s.cfg.DataDir); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "cp.id"))
	}
	for _, p := range candidates {
		if err := os.WriteFile(p, payload, 0o640); err == nil {
			written = append(written, p)
		}
	}
	return func() {
		for _, p := range written {
			_ = os.Remove(p)
		}
	}
}
