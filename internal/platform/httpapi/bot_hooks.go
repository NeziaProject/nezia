// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// BotS3Result is a narrow view of an S3 backup upload for in-process callers (e.g. Telegram bot).
type BotS3Result struct {
	Key       string
	Filename  string
	SizeBytes int
	Encrypted bool
	Pruned    int
}

// BotUpdatesInfo is a narrow view of Control Plane update availability for in-process callers.
type BotUpdatesInfo struct {
	CurrentVersion  string
	LatestVersion   string
	UpdateAvailable bool
	CanOTA          bool
	OTANodeName     string
	UpgradePending  string
	UpgradeError    string
	ReleaseURL      string
	Status          string
}

// BotCPUpgradeResult describes a queued 1-Click Control Plane OTA job.
type BotCPUpgradeResult struct {
	NodeID        string
	NodeName      string
	TargetVersion string
	Generation    int64
}

// TriggerS3BackupNow runs an immediate off-site S3 backup upload using saved S3 settings.
func (s *Server) TriggerS3BackupNow(ctx context.Context) (*BotS3Result, error) {
	res, err := s.executeS3BackupUpload(ctx, false)
	if err != nil {
		return nil, err
	}
	return &BotS3Result{
		Key:       res.Key,
		Filename:  res.Filename,
		SizeBytes: res.SizeBytes,
		Encrypted: res.Encrypted,
		Pruned:    res.Pruned,
	}, nil
}

// GetUpdatesSummary returns the cached or freshly fetched Control Plane update state.
func (s *Server) GetUpdatesSummary(ctx context.Context, force bool) (*BotUpdatesInfo, error) {
	checkEnabled := true
	if st, err := s.store.GetSetting(ctx, "update_check_enabled"); err == nil && st.Value == "false" {
		checkEnabled = false
	}
	var rel cachedRelease
	switch {
	case !checkEnabled:
		rel = cachedRelease{Status: "disabled"}
	case s.updates != nil:
		rel = s.updates.get(ctx, force)
	default:
		rel = cachedRelease{Status: "unreachable"}
	}
	s.fleet.ReconcileCompletedCPUpgrade(ctx)
	curVer := buildinfo.Version
	cpAvail := rel.Status == "ok" && rel.TagName != "" && vpn.CompareSemVer(curVer, rel.TagName) < 0
	summary := s.buildCPUpdateSummary(ctx, &rel, curVer, cpAvail)
	strField := func(k string) string {
		if v, ok := summary[k].(string); ok {
			return v
		}
		return ""
	}
	boolField := func(k string) bool {
		if v, ok := summary[k].(bool); ok {
			return v
		}
		return false
	}
	return &BotUpdatesInfo{
		CurrentVersion:  curVer,
		LatestVersion:   rel.TagName,
		UpdateAvailable: cpAvail,
		CanOTA:          boolField("can_ota"),
		OTANodeName:     strField("ota_node_name"),
		UpgradePending:  strField("upgrade_pending"),
		UpgradeError:    strField("upgrade_error"),
		ReleaseURL:      rel.HTMLURL,
		Status:          rel.Status,
	}, nil
}

// QueueControlPlaneOTA queues a 1-Click Control Plane OTA upgrade via the verified local agent.
func (s *Server) QueueControlPlaneOTA(ctx context.Context, targetVersion, actorID, contour string) (*BotCPUpgradeResult, error) {
	cpNodeID := ""
	if st, err := s.store.GetSetting(ctx, fleet.SettingCPOTANodeID); err == nil && st != nil {
		cpNodeID = strings.TrimSpace(st.Value)
	}
	if cpNodeID == "" {
		return nil, errors.New("no local privileged agent with cp-ota capability registered")
	}
	node, err := s.store.GetNodeByID(ctx, cpNodeID)
	if err != nil {
		return nil, errors.New("local cp-ota agent node not found")
	}
	if node.Status == domain.NodeStatusOffline {
		return nil, fmt.Errorf("local cp-ota agent (%s) is offline", node.Name)
	}
	target := strings.TrimSpace(targetVersion)
	if target == "" && s.updates != nil {
		rel := s.updates.get(ctx, false)
		if rel.Status == "ok" && rel.TagName != "" {
			target = rel.TagName
		}
	}
	if target != "" && !strings.HasPrefix(target, "v") {
		target = "v" + target
	}
	if !reUpgradeTag.MatchString(target) {
		return nil, errors.New("valid target release version (vX.Y.Z) is required")
	}
	cur := strings.TrimSpace(buildinfo.Version)
	if cur != "" && cur != "dev" && vpn.CompareSemVer(cur, target) >= 0 {
		return nil, fmt.Errorf("control plane is already at %s (>= %s)", cur, target)
	}
	if uErr := s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.SettingCPUpgradeTarget, Value: target}); uErr != nil {
		return nil, uErr
	}
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.SettingCPUpgradeError, Value: ""})
	gen, err := s.store.BumpNodeGeneration(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	_ = s.store.InsertFleetEvent(ctx, &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "cp_upgrade_queued",
		Message: fmt.Sprintf("Control Plane OTA queued via %s to %s via local agent %s (rev %d)", contour, target, node.Name, gen),
	})
	_ = s.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID: actorID, Contour: contour, Action: "upgrade_control_plane", TargetID: node.ID,
	})
	return &BotCPUpgradeResult{
		NodeID:        node.ID,
		NodeName:      node.Name,
		TargetVersion: target,
		Generation:    gen,
	}, nil
}
