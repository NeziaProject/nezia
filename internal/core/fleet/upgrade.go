// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const agentUpgradeKeyPrefix = "agent_upgrade:"

// AgentUpgradeSettingKey returns the settings key storing a pending OTA target version for nodeID.
func AgentUpgradeSettingKey(nodeID string) string {
	return agentUpgradeKeyPrefix + strings.TrimSpace(nodeID)
}

func (s *Service) pendingAgentUpgrade(ctx context.Context, node *domain.Node) string {
	st, err := s.Store.GetSetting(ctx, AgentUpgradeSettingKey(node.ID))
	if err != nil {
		return ""
	}
	target := strings.TrimSpace(st.Value)
	if target == "" {
		return ""
	}
	if node.AgentVersion != "" && node.AgentVersion != "dev" && vpn.CompareSemVer(node.AgentVersion, target) >= 0 {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeSettingKey(node.ID), Value: ""})
		return ""
	}
	return target
}

func (s *Service) clearCompletedAgentUpgrade(ctx context.Context, node *domain.Node) {
	st, err := s.Store.GetSetting(ctx, AgentUpgradeSettingKey(node.ID))
	if err != nil {
		return
	}
	target := strings.TrimSpace(st.Value)
	if target == "" || node.AgentVersion == "" || node.AgentVersion == "dev" {
		return
	}
	if vpn.CompareSemVer(node.AgentVersion, target) >= 0 {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeSettingKey(node.ID), Value: ""})
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: "info", Kind: "agent_upgraded",
			Message: fmt.Sprintf("Node %s agent upgraded to %s", node.Name, node.AgentVersion),
		})
	}
}
