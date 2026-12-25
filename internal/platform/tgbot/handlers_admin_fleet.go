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
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (m *Manager) showAdminFleet(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User) {
	nodes, err := m.store.ListNodes(ctx)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	if len(nodes) == 0 {
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: tr(user.Language, "btn_back"), CallbackData: cbAdmMenu}},
		}}
		m.sendHTML(ctx, b, chatID, tr(user.Language, "fleet_empty"), kb)
		return
	}
	var sb strings.Builder
	sb.WriteString(tr(user.Language, "fleet_title"))
	rows := make([][]models.InlineKeyboardButton, 0, len(nodes)+1)
	for i := range nodes {
		n := &nodes[i]
		icon := nodeStatusIcon(n.Status)
		fmt.Fprintf(&sb, "\n%s <b>%s</b> [%s] · rev <code>%d/%d</code>",
			icon, esc(n.Name), esc(string(n.Role)), n.ReportedGeneration, n.DesiredGeneration)
		btnLabel := fmt.Sprintf("%s %s (%s)", icon, n.Name, n.Role)
		rows = append(rows, []models.InlineKeyboardButton{{Text: btnLabel, CallbackData: "adm:node:view:" + n.ID}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: cbAdmMenu}})
	m.sendHTML(ctx, b, chatID, sb.String(), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) showAdminNodeDetail(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, nodeID string) {
	n, err := m.store.GetNodeByID(ctx, nodeID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	seen := tr(user.Language, "never")
	if n.LastSeenAt != nil {
		seen = time.Since(*n.LastSeenAt).Round(time.Second).String() + " ago"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s <b>%s</b> [%s]\n", nodeStatusIcon(n.Status), esc(n.Name), esc(string(n.Role)))
	fmt.Fprintf(&sb, "Endpoint: <code>%s</code>\n", esc(n.Endpoint))
	fmt.Fprintf(&sb, "Agent: <code>%s</code> · Engine: <code>%s</code>\n", esc(n.AgentVersion), esc(string(n.Engine)))
	fmt.Fprintf(&sb, "Rev: <code>%d/%d</code> · Seen: <code>%s</code>", n.ReportedGeneration, n.DesiredGeneration, esc(seen))

	if tel := formatNodeAuditSummary(n.LastAudit); tel != "" {
		sb.WriteString("\n\n" + tel)
	}

	isRU := normalizeLang(user.Language) == langRU
	syncLbl, hardenLbl, upgLbl := "🔄 Sync", "🛡 Harden", "⬆️ Upgrade Agent"
	if isRU {
		syncLbl, hardenLbl, upgLbl = "🔄 Синхронизировать", "🛡 Применить защиту", "⬆️ Обновить агента"
	}
	rows := [][]models.InlineKeyboardButton{
		{
			{Text: syncLbl, CallbackData: "adm:node:sync:" + n.ID},
			{Text: hardenLbl, CallbackData: "adm:node:harden:" + n.ID},
		},
	}
	if canQueueAgentUpgrade(n) {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: upgLbl + " (" + buildinfo.Version + ")", CallbackData: "adm:node:upgrade:" + n.ID},
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: tr(user.Language, "btn_back"), CallbackData: "adm:fleet"}})
	m.sendHTML(ctx, b, chatID, sb.String(), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (m *Manager) handleAdminNodeAction(ctx context.Context, b *bot.Bot, chatID int64, user *domain.User, action, nodeID string) {
	n, err := m.store.GetNodeByID(ctx, nodeID)
	if err != nil {
		m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
		return
	}
	isRU := normalizeLang(user.Language) == langRU
	var msg string
	switch action {
	case "sync":
		gen, bErr := m.store.BumpNodeGeneration(ctx, n.ID)
		if bErr != nil {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
			return
		}
		if isRU {
			msg = fmt.Sprintf("🔄 Синхронизация <b>%s</b> запущена (rev <code>%d</code>).", esc(n.Name), gen)
		} else {
			msg = fmt.Sprintf("🔄 Sync queued for <b>%s</b> (rev <code>%d</code>).", esc(n.Name), gen)
		}
	case "harden":
		if n.Engine == domain.EngineDocker {
			n.HardeningProfile = "docker-safe"
		} else {
			n.HardeningProfile = "enforce-d47"
		}
		if uErr := m.store.UpdateNode(ctx, n); uErr != nil {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
			return
		}
		gen, _ := m.store.BumpNodeGeneration(ctx, n.ID)
		_ = m.store.InsertFleetEvent(ctx, &domain.FleetEvent{
			NodeID: n.ID, Severity: "info", Kind: "harden_queued",
			Message: fmt.Sprintf("Node %s hardening queued via Telegram (%s, rev %d)", n.Name, n.HardeningProfile, gen),
		})
		_ = m.store.InsertAuditLog(ctx, &domain.AuditLog{ActorID: user.ID, Contour: contourBot, Action: "harden_node", TargetID: n.ID})
		if isRU {
			msg = fmt.Sprintf("🛡 Защита <code>%s</code> поставлена в очередь для <b>%s</b> (rev <code>%d</code>).", esc(n.HardeningProfile), esc(n.Name), gen)
		} else {
			msg = fmt.Sprintf("🛡 Hardening <code>%s</code> queued for <b>%s</b> (rev <code>%d</code>).", esc(n.HardeningProfile), esc(n.Name), gen)
		}
	case "upgrade":
		target := strings.TrimSpace(buildinfo.Version)
		if target == "" || target == "dev" {
			m.sendHTML(ctx, b, chatID, tr(user.Language, "err_generic"), nil)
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
		if isRU {
			msg = fmt.Sprintf("⬆️ Обновление агента <b>%s</b> до <code>%s</code> поставлено в очередь (rev <code>%d</code>).", esc(n.Name), esc(target), gen)
		} else {
			msg = fmt.Sprintf("⬆️ Agent upgrade for <b>%s</b> to <code>%s</code> queued (rev <code>%d</code>).", esc(n.Name), esc(target), gen)
		}
	default:
		return
	}
	kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: tr(user.Language, "btn_back"), CallbackData: "adm:node:view:" + n.ID}},
	}}
	m.sendHTML(ctx, b, chatID, msg, kb)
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
			CPUPercent  float64 `json:"cpu_percent"`
			RAMUsedMB   int64   `json:"ram_used_mb"`
			RAMTotalMB  int64   `json:"ram_total_mb"`
			DiskFreeGB  float64 `json:"disk_free_gb"`
			DiskTotalGB float64 `json:"disk_total_gb"`
			UptimeSec   int64   `json:"uptime_sec"`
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
	return strings.Join(parts, "\n")
}
