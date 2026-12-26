// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) handleAdminNodeCallback(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, rest string) {
	switch {
	case strings.HasPrefix(rest, "view:"):
		m.showAdminNodeDetail(ctx, b, cb.chatID, cb.msgID, user, strings.TrimPrefix(rest, "view:"))
	case strings.HasPrefix(rest, "sync:"):
		m.handleAdminNodeAction(ctx, b, cb, user, "sync", strings.TrimPrefix(rest, "sync:"))
	case strings.HasPrefix(rest, "harden:"):
		m.handleAdminNodeAction(ctx, b, cb, user, "harden", strings.TrimPrefix(rest, "harden:"))
	case strings.HasPrefix(rest, "upgrade:"):
		m.handleAdminNodeAction(ctx, b, cb, user, "upgrade", strings.TrimPrefix(rest, "upgrade:"))
	}
}

func (m *Manager) showAdminFleet(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User) {
	nodes, err := m.store.ListNodes(ctx)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	if len(nodes) == 0 {
		kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)})
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "fleet_empty"), kb)
		return
	}
	var sb strings.Builder
	sb.WriteString(tr(user.Language, "fleet_title"))
	rows := make([][]models.InlineKeyboardButton, 0, len(nodes)+1)
	for i := range nodes {
		n := &nodes[i]
		icon := nodeStatusIcon(n.Status)
		fmt.Fprintf(&sb, "\n%s <b>%s</b> [%s] · v<code>%s</code> · rev <code>%d/%d</code>",
			icon, esc(n.Name), esc(string(n.Role)), esc(n.AgentVersion), n.ReportedGeneration, n.DesiredGeneration)
		btnLabel := fmt.Sprintf("%s %s (%s)", icon, n.Name, n.Role)
		rows = append(rows, []models.InlineKeyboardButton{btnDefault(btnLabel, "adm:node:view:"+n.ID)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), cbAdmMenu)})
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), inlineKB(rows...))
}

func (m *Manager) showAdminNodeDetail(ctx context.Context, b *bot.Bot, chatID int64, msgID int, user *domain.User, nodeID string) {
	n, err := m.store.GetNodeByID(ctx, nodeID)
	if err != nil {
		m.editOrSend(ctx, b, chatID, msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	now := time.Now().UTC()
	seen := formatRelativeTime(user.Language, n.LastSeenAt, now)
	peers, _, _ := m.store.ListPeers(ctx, &store.PeerFilter{NodeID: n.ID, Limit: 500})
	onlinePeers := 0
	for i := range peers {
		if peerOnline(&peers[i], now) {
			onlinePeers++
		}
	}

	var sb strings.Builder
	sb.WriteString(tr(user.Language, "node_detail_hdr",
		nodeStatusIcon(n.Status), esc(n.Name), esc(string(n.Role)),
		esc(n.Endpoint), esc(n.AgentVersion), esc(string(n.Engine)),
		len(peers), onlinePeers, n.ReportedGeneration, n.DesiredGeneration, esc(seen),
	))

	if ifaces, iErr := m.store.ListNodeInterfaces(ctx, n.ID); iErr == nil && len(ifaces) > 0 {
		names := make([]string, 0, len(ifaces))
		for i := range ifaces {
			names = append(names, fmt.Sprintf("%s:%d", ifaces[i].Name, ifaces[i].ListenPort))
		}
		fmt.Fprintf(&sb, "\nInterfaces: <code>%s</code>", esc(strings.Join(names, ", ")))
	}

	if tel := formatNodeAuditSummary(n.LastAudit); tel != "" {
		sb.WriteString("\n\n" + tel)
	}

	rows := [][]models.InlineKeyboardButton{
		{
			btnPrimary(tr(user.Language, "btn_sync"), "adm:node:sync:"+n.ID),
			btnDefault(tr(user.Language, "btn_harden"), "adm:node:harden:"+n.ID),
		},
	}
	if canQueueAgentUpgrade(n) {
		rows = append(rows, []models.InlineKeyboardButton{
			btnSuccess(tr(user.Language, "btn_upgrade_agent")+" ("+buildinfo.Version+")", "adm:node:upgrade:"+n.ID),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		btnDefault(tr(user.Language, "btn_admin_peers"), "adm:peers:n:"+n.ID+":0"),
		btnDefault(tr(user.Language, "btn_back"), "adm:fleet"),
	})
	m.editOrSend(ctx, b, chatID, msgID, sb.String(), inlineKB(rows...))
}

func (m *Manager) handleAdminNodeAction(ctx context.Context, b *bot.Bot, cb *cbCtx, user *domain.User, action, nodeID string) {
	n, err := m.store.GetNodeByID(ctx, nodeID)
	if err != nil {
		m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "err_generic"), nil)
		return
	}
	var msg string
	switch action {
	case "sync":
		gen, bErr := m.store.BumpNodeGeneration(ctx, n.ID)
		if bErr != nil {
			m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "err_generic"), nil)
			return
		}
		msg = tr(user.Language, "node_sync_queued", esc(n.Name), gen)
	case "harden":
		if n.Engine == domain.EngineDocker {
			n.HardeningProfile = "docker-safe"
		} else {
			n.HardeningProfile = "enforce-d47"
		}
		if uErr := m.store.UpdateNode(ctx, n); uErr != nil {
			m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "err_generic"), nil)
			return
		}
		gen, _ := m.store.BumpNodeGeneration(ctx, n.ID)
		_ = m.store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: n.ID, Severity: "info", Kind: "harden_queued",
			Message: fmt.Sprintf("Node %s hardening queued via Telegram (%s, rev %d)", n.Name, n.HardeningProfile, gen),
		})
		_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: user.ID, Contour: contourBot, Action: "harden_node", TargetID: n.ID})
		msg = tr(user.Language, "node_harden_queued", esc(n.HardeningProfile), esc(n.Name), gen)
	case "upgrade":
		target := strings.TrimSpace(buildinfo.Version)
		if target == "" || target == "dev" {
			m.editOrSend(ctx, b, cb.chatID, cb.msgID, tr(user.Language, "err_generic"), nil)
			return
		}
		_ = m.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.AgentUpgradeSettingKey(n.ID), Value: target})
		_ = m.store.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.AgentUpgradeErrSettingKey(n.ID), Value: ""})
		gen, _ := m.store.BumpNodeGeneration(ctx, n.ID)
		_ = m.store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: n.ID, Severity: "info", Kind: "agent_upgrade_queued",
			Message: fmt.Sprintf("Node %s agent upgrade queued via Telegram to %s (rev %d)", n.Name, target, gen),
		})
		_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: user.ID, Contour: contourBot, Action: "upgrade_node_agent", TargetID: n.ID})
		msg = tr(user.Language, "node_upgrade_queued", esc(n.Name), esc(target), gen)
	default:
		return
	}
	cb.toast(ctx, b, tr(user.Language, "toast_queued"), false)
	kb := inlineKB([]models.InlineKeyboardButton{btnDefault(tr(user.Language, "btn_back"), "adm:node:view:"+n.ID)})
	m.editOrSend(ctx, b, cb.chatID, cb.msgID, msg, kb)
}

func nodeStatusIcon(st domain.NodeStatus) string {
	switch st {
	case domain.NodeStatusOffline:
		return "🔴"
	case domain.NodeStatusDraining:
		return "🟡"
	default:
		return "🟢"
	}
}

func canQueueAgentUpgrade(n *domain.Node) bool {
	target := strings.TrimSpace(buildinfo.Version)
	if target == "" || target == "dev" || n.AgentVersion == "" || n.AgentVersion == "dev" {
		return false
	}
	return vpn.CompareSemVer(n.AgentVersion, "v1.3.0") >= 0 && vpn.CompareSemVer(n.AgentVersion, target) < 0
}

func formatNodeAuditSummary(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var a struct {
		Score  string `json:"score"`
		System struct {
			RAMUsedMB   int64    `json:"ram_used_mb"`
			RAMTotalMB  int64    `json:"ram_total_mb"`
			DiskFreeGB  float64  `json:"disk_free_gb"`
			DiskTotalGB float64  `json:"disk_total_gb"`
			UptimeSec   int64    `json:"uptime_sec"`
			Issues      []string `json:"issues"`
		} `json:"system"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return ""
	}
	var parts []string
	if a.System.RAMTotalMB > 0 {
		parts = append(parts, fmt.Sprintf("RAM: <code>%d/%d MB</code>", a.System.RAMUsedMB, a.System.RAMTotalMB))
	}
	if a.System.DiskTotalGB > 0 {
		parts = append(parts, fmt.Sprintf("Disk: <code>%.1f/%.0f GB free</code>", a.System.DiskFreeGB, a.System.DiskTotalGB))
	}
	if a.System.UptimeSec > 0 {
		parts = append(parts, fmt.Sprintf("Uptime: <code>%dh</code>", a.System.UptimeSec/3600))
	}
	if a.Score != "" {
		parts = append(parts, fmt.Sprintf("Audit: <code>%s</code>", esc(a.Score)))
	}
	for i, issue := range a.System.Issues {
		if i >= 4 {
			break
		}
		parts = append(parts, "⚠️ "+esc(issue))
	}
	return strings.Join(parts, "\n")
}
