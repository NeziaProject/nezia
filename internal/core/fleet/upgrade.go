// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	agentUpgradeKeyPrefix    = "agent_upgrade:"
	agentUpgradeErrKeyPrefix = "agent_upgrade_err:"
	awgSetupKeyPrefix        = "awg_setup:"
	awgSetupErrKeyPrefix     = "awg_setup_err:"
	sshHardenKeyPrefix       = "ssh_harden:"
)

// SSHHardenSpec is an operator-approved Zero-SSH OpenSSH hardening task queued for an agent.
type SSHHardenSpec struct {
	RequestID           string `json:"request_id"`
	DisablePasswordAuth bool   `json:"disable_password_auth"`
	SSHPort             int    `json:"ssh_port,omitempty"`
	AuthorizedKey       string `json:"authorized_key,omitempty"`
	TargetGen           int64  `json:"target_gen,omitempty"`
}

// AWGSetupSpec is a declarative operator-approved AWG 3.1+ Mode A setup task queued for a pull-only agent.
type AWGSetupSpec struct {
	RequestID              string `json:"request_id"`
	Mode                   string `json:"mode"`
	Engine                 string `json:"engine,omitempty"`
	UpgradeKernelAndReboot bool   `json:"upgrade_kernel_and_reboot,omitempty"`
	InterfaceName          string `json:"interface_name"`
	ListenPort             int    `json:"listen_port"`
	SubnetPrefix           string `json:"subnet_prefix"`
	I1                     string `json:"i1,omitempty"`
	TargetGen              int64  `json:"target_gen,omitempty"`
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

// AWGSetupErrSettingKey returns the settings key storing the last failed AWG setup error for nodeID.
func AWGSetupErrSettingKey(nodeID string) string {
	return awgSetupErrKeyPrefix + strings.TrimSpace(nodeID)
}

// SSHHardenSettingKey returns the settings key storing a pending Zero-SSH hardening task for nodeID.
func SSHHardenSettingKey(nodeID string) string {
	return sshHardenKeyPrefix + strings.TrimSpace(nodeID)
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

func (s *Service) clearCompletedAgentUpgrade(ctx context.Context, node *domain.Node, prevVersion string) {
	if node.AgentVersion != "" && node.AgentVersion != "dev" && prevVersion != "" &&
		vpn.CompareSemVer(prevVersion, node.AgentVersion) < 0 {
		// Any successful version bump (including manual SSH upgrade) clears stale OTA errors.
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeErrSettingKey(node.ID), Value: ""})
	}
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
		msg := fmt.Sprintf("Node %s agent upgraded to %s", node.Name, node.AgentVersion)
		_ = s.Store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: node.ID, Severity: severityInfo, Kind: "agent_upgraded",
			Message: msg,
		})
		s.emit(&plugins.Event{
			Type:     "agent.upgraded",
			NodeID:   node.ID,
			Severity: severityInfo,
			Message:  msg,
		})
	}
}

func (s *Service) recordAgentUpgradeFailure(ctx context.Context, node *domain.Node, detail string) {
	trimmed := strings.TrimSpace(detail)
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeSettingKey(node.ID), Value: ""})
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AgentUpgradeErrSettingKey(node.ID), Value: trimmed})
	msg := fmt.Sprintf("Node %s agent upgrade failed: %s", node.Name, trimmed)
	if trimmed == "" {
		msg = fmt.Sprintf("Node %s agent upgrade failed", node.Name)
	}
	s.emit(&plugins.Event{
		Type:     "agent.upgrade_failed",
		NodeID:   node.ID,
		Severity: severityCrit,
		Message:  msg,
	})
}

func (s *Service) pendingAWGSetup(ctx context.Context, node *domain.Node) *AWGSetupSpec {
	st, err := s.Store.GetSetting(ctx, AWGSetupSettingKey(node.ID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return nil
	}
	var spec AWGSetupSpec
	if err := json.Unmarshal([]byte(st.Value), &spec); err != nil || spec.RequestID == "" || strings.TrimSpace(spec.InterfaceName) == "" {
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
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupErrSettingKey(node.ID), Value: ""})
	}
}

func (s *Service) recordAWGSetupFailure(ctx context.Context, node *domain.Node, detail string) {
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupSettingKey(node.ID), Value: ""})
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: AWGSetupErrSettingKey(node.ID), Value: strings.TrimSpace(detail)})
}

func (s *Service) pendingSSHHarden(ctx context.Context, node *domain.Node) *SSHHardenSpec {
	st, err := s.Store.GetSetting(ctx, SSHHardenSettingKey(node.ID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return nil
	}
	var spec SSHHardenSpec
	if err := json.Unmarshal([]byte(st.Value), &spec); err != nil || spec.RequestID == "" {
		return nil
	}
	if spec.TargetGen > 0 && node.ReportedGeneration >= spec.TargetGen {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SSHHardenSettingKey(node.ID), Value: ""})
		return nil
	}
	return &spec
}

func (s *Service) clearFinishedSSHHarden(ctx context.Context, node *domain.Node, force bool) {
	st, err := s.Store.GetSetting(ctx, SSHHardenSettingKey(node.ID))
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return
	}
	if force {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SSHHardenSettingKey(node.ID), Value: ""})
		return
	}
	var spec SSHHardenSpec
	if err := json.Unmarshal([]byte(st.Value), &spec); err != nil {
		return
	}
	if spec.TargetGen == 0 || node.ReportedGeneration >= spec.TargetGen {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: SSHHardenSettingKey(node.ID), Value: ""})
	}
}

func containerNameFromConfig(raw json.RawMessage, fallback string) string {
	var cfg struct {
		Container string `json:"container"`
	}
	if err := json.Unmarshal(raw, &cfg); err == nil && strings.TrimSpace(cfg.Container) != "" {
		return strings.TrimSpace(cfg.Container)
	}
	return fallback
}

func extractHost(endpoint string) string {
	s := strings.TrimSpace(endpoint)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(s, "[]")
}

func monotonicDelta(current, previous int64) int64 {
	if current < 0 {
		return 0
	}
	if current < previous {
		return current
	}
	return current - previous
}
