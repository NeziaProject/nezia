// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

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
	if err = decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid upgrade payload")
		return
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
	_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.AgentUpgradeErrSettingKey(node.ID),
		Value: "",
	})
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "agent_upgrade_queued",
		Message: fmt.Sprintf("Node %s agent upgrade queued to %s (rev %d)", node.Name, target, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "upgrade_node_agent", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"node_id":            node.ID,
		"target_version":     target,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleSetupNodeAWG(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if node.Role == domain.NodeRoleRelay {
		writeError(w, http.StatusBadRequest, "L4 relay nodes do not host VPN interfaces")
		return
	}
	var req struct {
		Mode                   string   `json:"mode"`
		Engine                 string   `json:"engine"`
		UpgradeKernelAndReboot bool     `json:"upgrade_kernel_and_reboot"`
		InterfaceName          string   `json:"interface_name"`
		ListenPort             int      `json:"listen_port"`
		SubnetPrefix           string   `json:"subnet_prefix"`
		I1                     string   `json:"i1"`
		AllowedSources         []string `json:"allowed_sources"`
	}
	if err = decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid AWG setup payload")
		return
	}
	if strings.TrimSpace(req.InterfaceName) == "" {
		req.InterfaceName = "awg0"
	}
	if strings.TrimSpace(req.Mode) == "" {
		req.Mode = "parallel"
	}
	var normACL []string
	if len(req.AllowedSources) > 0 {
		var aclErr error
		normACL, aclErr = fleet.NormalizeAllowedSources(req.AllowedSources)
		if aclErr != nil {
			writeError(w, http.StatusBadRequest, aclErr.Error())
			return
		}
	}
	plan, err := vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
		Mode:                   req.Mode,
		Engine:                 req.Engine,
		InterfaceName:          req.InterfaceName,
		ListenPort:             req.ListenPort,
		SubnetPrefix:           req.SubnetPrefix,
		I1:                     req.I1,
		UpgradeKernelAndReboot: req.UpgradeKernelAndReboot,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}

	// C-01 / H-26: persist declarative SetupAWG spec BEFORE bumping generation so the agent
	// never observes a bumped generation without the queued task.
	spec := &fleet.AWGSetupSpec{
		RequestID:              uuid.NewString(),
		Mode:                   plan.Mode,
		Engine:                 plan.Engine,
		UpgradeKernelAndReboot: plan.UpgradeKernelAndReboot,
		InterfaceName:          plan.InterfaceName,
		ListenPort:             plan.ListenPort,
		SubnetPrefix:           plan.SubnetPrefix,
		I1:                     plan.I1,
		TargetGen:              node.DesiredGeneration + 1,
	}
	rawSpec, err := json.Marshal(spec)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.AWGSetupSettingKey(node.ID),
		Value: string(rawSpec),
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	if len(normACL) > 0 {
		if rawACL, mErr := json.Marshal(normACL); mErr == nil {
			_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
				Key:   fleet.PendingInterfaceACLKey(node.ID, plan.InterfaceName),
				Value: string(rawACL),
			})
		}
	}
	_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.AWGSetupErrSettingKey(node.ID),
		Value: "",
	})
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if gen != spec.TargetGen {
		spec.TargetGen = gen
		if updated, mErr := json.Marshal(spec); mErr == nil {
			_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: fleet.AWGSetupSettingKey(node.ID), Value: string(updated)})
		}
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "awg_setup_queued",
		Message: fmt.Sprintf("Node %s AWG 3.1+ (%s) setup queued (%s :%d/udp, rev %d)", node.Name, plan.Engine, plan.InterfaceName, plan.ListenPort, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "setup_node_awg", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":         spec.RequestID,
		"engine":             plan.Engine,
		"interface_name":     plan.InterfaceName,
		"listen_port":        plan.ListenPort,
		"subnet_prefix":      plan.SubnetPrefix,
		keyDesiredGeneration: gen,
		"i1_warning":         plan.I1Warning,
	})
}

func (s *Server) handleForceReconcile(w http.ResponseWriter, r *http.Request) {
	gen, err := s.store.BumpNodeGeneration(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{keyDesiredGeneration: gen})
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if cpID := s.cpOTANodeID(r.Context()); cpID != "" && id == cpID {
		writeError(w, http.StatusConflict, "cannot delete the primary Control Plane node")
		return
	}
	if err := s.store.DeleteNode(r.Context(), id); err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{ActorID: actorFrom(r.Context()).AdminID, Action: "delete_node", TargetID: id})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) bumpDependentsAfterNodePatch(ctx context.Context, nodeID string, safeMergeChanged, endpointChanged bool) {
	if safeMergeChanged || endpointChanged {
		_, _ = s.store.BumpNodeGeneration(ctx, nodeID)
	}
	if !endpointChanged {
		return
	}
	if relays, err := s.store.ListRelays(ctx, nodeID); err == nil {
		for i := range relays {
			if relays[i].RelayNodeID != nil && *relays[i].RelayNodeID != "" {
				_, _ = s.store.BumpNodeGeneration(ctx, *relays[i].RelayNodeID)
			}
		}
	}
	if cpID := s.cpOTANodeID(ctx); cpID != "" && cpID != nodeID {
		_, _ = s.store.BumpNodeGeneration(ctx, cpID)
	}
}
