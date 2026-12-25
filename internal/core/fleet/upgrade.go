// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	agentUpgradeKeyPrefix    = "agent_upgrade:"
	agentUpgradeErrKeyPrefix = "agent_upgrade_err:"
	awgSetupKeyPrefix        = "awg_setup:"
)

// AWGSetupSpec is an operator-approved AWG 3.1+ Mode A setup task queued for a pull-only agent.
type AWGSetupSpec struct {
	RequestID     string `json:"request_id"`
	Mode          string `json:"mode"`
	InterfaceName string `json:"interface_name"`
	ListenPort    int    `json:"listen_port"`
	SubnetPrefix  string `json:"subnet_prefix"`
	Script        string `json:"script"`
	TargetGen     int64  `json:"target_gen,omitempty"`
}

// AgentUpgradeSettingKey returns the settings key storing a pending OTA target version for nodeID.
func AgentUpgradeSettingKey(nodeID string) string {
	return agentUpgradeKeyPrefix + strings.TrimSpace(nodeID)
}

// AgentUpgradeErrSettingKey returns the settings key storing the last failed OTA error for nodeID.
func AgentUpgradeErrSettingKey(nodeID string) string {
	return agentUpgradeErrKeyPrefix + strings.TrimSpace(nodeID)
}

// AWGSetupSettingKey returns the settings key storing a pending AWG 3.1+ setup task for nodeID.
func AWGSetupSettingKey(nodeID string) string {
	return awgSetupKeyPrefix + strings.TrimSpace(nodeID)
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
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeErrSettingKey(node.ID), Value: ""})
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: "info", Kind: "agent_upgraded",
			Message: fmt.Sprintf("Node %s agent upgraded to %s", node.Name, node.AgentVersion),
		})
	}
}

func (s *Service) recordAgentUpgradeFailure(ctx context.Context, node *domain.Node, detail string) {
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeSettingKey(node.ID), Value: ""})
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeErrSettingKey(node.ID), Value: strings.TrimSpace(detail)})
}

func (s *Service) pendingAWGSetup(ctx context.Context, node *domain.Node) *AWGSetupSpec {
	st, err := s.Store.GetSetting(ctx, AWGSetupSettingKey(node.ID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return nil
	}
	var spec AWGSetupSpec
	if err := json.Unmarshal([]byte(st.Value), &spec); err != nil || spec.RequestID == "" || spec.Script == "" {
		return nil
	}
	if spec.TargetGen > 0 && node.ReportedGeneration >= spec.TargetGen {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupSettingKey(node.ID), Value: ""})
		return nil
	}
	return &spec
}

func (s *Service) clearFinishedAWGSetup(ctx context.Context, node *domain.Node) {
	st, err := s.Store.GetSetting(ctx, AWGSetupSettingKey(node.ID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return
	}
	var spec AWGSetupSpec
	if err := json.Unmarshal([]byte(st.Value), &spec); err != nil {
		return
	}
	if spec.TargetGen == 0 || node.ReportedGeneration >= spec.TargetGen {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupSettingKey(node.ID), Value: ""})
	}
}
