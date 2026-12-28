// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	// SettingCPOTANodeID stores the node ID of the local agent capable of upgrading nezia.service.
	SettingCPOTANodeID = "cp_ota_node_id"
	// SettingCPUpgradeTarget stores a queued target release tag (vX.Y.Z) for Control Plane OTA.
	SettingCPUpgradeTarget = "cp_upgrade_target"
	// SettingCPUpgradeError stores the last Control Plane OTA failure message, if any.
	SettingCPUpgradeError = "cp_upgrade_err"
	// CapabilityCPOTA is advertised by a local agent running alongside nezia.service.
	CapabilityCPOTA = "cp-ota"
)

func (s *Service) recordCPOTACapability(ctx context.Context, node *domain.Node, capabilities []string, cpInstanceID string) {
	// Require an exact constant-time match against this Control Plane's runtime /run/nezia/cp.id
	// so a remote host with a stale or separate nezia.service can NEVER claim cp-ota.
	hasCP := slices.Contains(capabilities, CapabilityCPOTA) &&
		s.CPInstanceID != "" &&
		strings.TrimSpace(cpInstanceID) != "" &&
		auth.EqualConstantTime(strings.TrimSpace(cpInstanceID), s.CPInstanceID)
	curNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	switch {
	case hasCP && curNodeID != node.ID:
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPOTANodeID, Value: node.ID})
	case !hasCP && curNodeID == node.ID:
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPOTANodeID, Value: ""})
	}
}

func (s *Service) syncCPOTAFromReport(ctx context.Context, node *domain.Node, cpInstanceID string) {
	if s.CPInstanceID == "" {
		return
	}
	curNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	matched := strings.TrimSpace(cpInstanceID) != "" &&
		auth.EqualConstantTime(strings.TrimSpace(cpInstanceID), s.CPInstanceID)
	switch {
	case matched && curNodeID != node.ID:
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPOTANodeID, Value: node.ID})
	case !matched && curNodeID == node.ID:
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPOTANodeID, Value: ""})
	}
}

// ReconcileCompletedCPUpgrade clears any queued CP upgrade once the running binary reaches target.
func (s *Service) ReconcileCompletedCPUpgrade(ctx context.Context) {
	target := s.settingValue(ctx, SettingCPUpgradeTarget)
	cur := strings.TrimSpace(buildinfo.Version)
	if target == "" || cur == "" || cur == "dev" {
		return
	}
	if vpn.CompareSemVer(cur, target) >= 0 {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPUpgradeTarget, Value: ""})
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPUpgradeError, Value: ""})
		cpNodeID := s.settingValue(ctx, SettingCPOTANodeID)
		msg := "Control Plane upgraded to " + cur
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: cpNodeID, Severity: severityInfo, Kind: "cp_upgraded",
			Message: msg,
		})
		s.emit(&plugins.Event{
			Type:     "cp.upgraded",
			NodeID:   cpNodeID,
			Severity: severityInfo,
			Message:  msg,
		})
	}
}

func (s *Service) pendingCPUpgrade(ctx context.Context, node *domain.Node) string {
	cpNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	if cpNodeID == "" || cpNodeID != node.ID {
		return ""
	}
	s.ReconcileCompletedCPUpgrade(ctx)
	return s.settingValue(ctx, SettingCPUpgradeTarget)
}

func (s *Service) recordCPUpgradeFailure(ctx context.Context, node *domain.Node, detail string) {
	// H-16: only the designated local cp-ota node may mutate CP upgrade state.
	cpNodeID := s.settingValue(ctx, SettingCPOTANodeID)
	if node == nil || cpNodeID == "" || cpNodeID != node.ID {
		return
	}
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPUpgradeTarget, Value: ""})
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SettingCPUpgradeError, Value: strings.TrimSpace(detail)})
}

func (s *Service) settingValue(ctx context.Context, key string) string {
	st, err := s.Store.GetSetting(ctx, key)
	if err != nil || st == nil {
		return ""
	}
	return strings.TrimSpace(st.Value)
}
