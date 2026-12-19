// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

// TransformOptions controls optional migration behaviors during v1 -> v2 conversion.
type TransformOptions struct {
	BotToken    string // Optional v1 Telegram bot token to seal into system_settings
	BotAdminIDs string // Optional comma-separated Telegram admin IDs
	Now         time.Time
}

// V2Plan holds the complete, FK-ordered Nezia 2.0 dataset ready for SQLite insertion.
type V2Plan struct {
	Users            []domain.User
	Admins           []domain.AdminAccount
	Nodes            []domain.Node
	NodeInterfaces   []domain.NodeInterface
	Relays           []domain.RelayForward
	Peers            []domain.Peer
	DeliveryTokens   []domain.DeliveryToken
	Requests         []domain.VPNRequest
	Tickets          []domain.Ticket
	TicketMessages   []domain.TicketMessage
	TrafficSnapshots []domain.TrafficSnapshot
	AuditLogs        []domain.AuditLog
	Settings         []domain.SystemSetting
	Warnings         []string
}

// Transform converts a V1Snapshot into a deterministic, FK-consistent V2Plan.
func Transform(snap *V1Snapshot, sealer *auth.Sealer, opts TransformOptions) (*V2Plan, error) {
	if snap == nil {
		return nil, errors.New("v1 snapshot is nil")
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	plan := &V2Plan{}
	userByTG := make(map[int64]string, len(snap.Users))
	knownUsers := make(map[string]bool, len(snap.Users))
	transformUsers(snap.Users, now, plan, userByTG, knownUsers)

	if err := transformAdmins(snap.AdminAccounts, sealer, now, plan); err != nil {
		return nil, err
	}

	nodeByV1ID := make(map[int64]string, len(snap.Nodes))
	nodeIfaceByV1ID := make(map[int64]string, len(snap.Nodes))
	fallbackNodeID := transformNodes(snap.Nodes, now, plan, nodeByV1ID, nodeIfaceByV1ID)

	peerByV1ID := make(map[int64]string, len(snap.VPNConfigs))
	peerNodeByV1ID := make(map[int64]string, len(snap.VPNConfigs))
	transformPeers(snap.VPNConfigs, now, plan, userByTG, knownUsers, nodeByV1ID, nodeIfaceByV1ID, fallbackNodeID, peerByV1ID, peerNodeByV1ID)

	transformDeliveryTokens(snap.DeliveryTokens, now, plan, peerByV1ID)
	transformRelays(snap.RelayForwards, now, plan, nodeByV1ID)
	transformRequests(snap.VPNRequests, now, plan, userByTG, knownUsers)
	transformTickets(snap.Tickets, snap.TicketMessages, now, plan, userByTG, knownUsers)
	transformTrafficSnapshots(snap.TrafficSnapshots, now, plan, peerNodeByV1ID)
	transformAuditLogs(snap.AuditLogs, now, plan)

	if err := transformSettings(snap.SystemSettings, sealer, opts, now, plan); err != nil {
		return nil, err
	}
	return plan, nil
}

func transformUsers(src []V1User, now time.Time, plan *V2Plan, byTG map[int64]string, known map[string]bool) {
	for i := range src {
		u := &src[i]
		uid := strings.TrimSpace(u.InstallationUUID)
		if _, err := uuid.Parse(uid); err != nil {
			uid = deterministicUUID("user", strconv.FormatInt(u.TelegramID, 10))
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("user tg=%d missing valid installation_uuid, generated %s", u.TelegramID, uid))
		}
		var tgPtr *int64
		if u.TelegramID != 0 {
			tg := u.TelegramID
			tgPtr = &tg
			byTG[tg] = uid
		}
		known[uid] = true
		fullName := strings.TrimSpace(strings.TrimSpace(deref(u.FirstName)) + " " + strings.TrimSpace(deref(u.LastName)))
		created := parsePGTime(u.RegisteredAt, now)
		plan.Users = append(plan.Users, domain.User{
			ID:            uid,
			TelegramID:    tgPtr,
			Username:      strings.TrimSpace(deref(u.Username)),
			FirstName:     fullName,
			Language:      "en",
			IsAdmin:       u.IsAdmin,
			APIKeyHash:    strings.TrimSpace(deref(u.APIKeyHash)),
			RejectedCount: u.ConsecutiveRejections,
			CreatedAt:     created,
			UpdatedAt:     created,
		})
	}
}

func transformAdmins(src []V1AdminAccount, sealer *auth.Sealer, now time.Time, plan *V2Plan) error {
	for i := range src {
		a := &src[i]
		if !a.IsActive {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped inactive admin account %q", a.Username))
			continue
		}
		if !strings.HasPrefix(a.PasswordHash, "$argon2id$") {
			return fmt.Errorf("admin %q has unsupported non-argon2id password hash", a.Username)
		}
		var totpEnc string
		var totpEnabled bool
		if rawSecret := strings.TrimSpace(deref(a.TOTPSecret)); rawSecret != "" {
			if sealer == nil {
				return fmt.Errorf("admin %q has totp_secret but no AES-256-GCM sealer is configured", a.Username)
			}
			sealed, err := sealer.Seal(rawSecret)
			if err != nil {
				return fmt.Errorf("seal totp secret for admin %q: %w", a.Username, err)
			}
			totpEnc = sealed
			totpEnabled = true
		}
		created := parsePGTime(a.CreatedAt, now)
		plan.Admins = append(plan.Admins, domain.AdminAccount{
			ID:            deterministicUUID("admin", fmt.Sprintf("%d:%s", a.ID, a.Username)),
			Username:      strings.TrimSpace(a.Username),
			PasswordHash:  a.PasswordHash,
			TOTPSecretEnc: totpEnc,
			TOTPEnabled:   totpEnabled,
			TelegramID:    a.TelegramID,
			LastLoginAt:   parsePGTimePtr(a.LastLoginAt),
			CreatedAt:     created,
			UpdatedAt:     created,
		})
	}
	return nil
}

func transformNodes(src []V1Node, now time.Time, plan *V2Plan, byV1ID, ifaceByV1ID map[int64]string) string {
	var fallbackID string
	for i := range src {
		n := &src[i]
		nid := deterministicUUID("node", fmt.Sprintf("%d:%s", n.ID, n.Name))
		byV1ID[n.ID] = nid
		if fallbackID == "" || n.Name == "local" {
			fallbackID = nid
		}
		role, warn := mapNodeRole(n.Role, n.Name)
		if warn != "" {
			plan.Warnings = append(plan.Warnings, warn)
		}
		status := mapNodeStatus(n.Status, deref(n.Health))
		engine, defaultIface := inferEngineAndIface(n.AWGServerConfig, role)
		ifaceByV1ID[n.ID] = defaultIface

		tokHash := strings.TrimSpace(deref(n.AgentTokenHash))
		if tokHash == "" {
			tokHash = "unassigned:" + nid
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("node %q had empty agent_token_hash; set non-auth placeholder", n.Name))
		}
		pollSec := n.PollInterval
		if pollSec <= 0 {
			pollSec = 30
		}
		created := parsePGTime(n.CreatedAt, now)
		clientParams := normalizeAWGClientParams(n.AWGClientParams, deref(n.Endpoint))

		plan.Nodes = append(plan.Nodes, domain.Node{
			ID:                 nid,
			Name:               strings.TrimSpace(n.Name),
			Role:               role,
			Status:             status,
			Engine:             engine,
			Endpoint:           strings.TrimSpace(deref(n.Endpoint)),
			AgentTokenHash:     tokHash,
			AgentVersion:       strings.TrimSpace(deref(n.AgentVersion)),
			PollIntervalSec:    pollSec,
			DesiredGeneration:  n.DesiredGeneration,
			ReportedGeneration: n.ReportedGeneration,
			HardeningProfile:   strings.TrimSpace(deref(n.HardeningProfile)),
			AWGServerConfig:    cleanJSON(n.AWGServerConfig),
			AWGClientParams:    clientParams,
			XrayServerConfig:   cleanJSON(n.XrayServerConfig),
			LastAudit:          cleanJSON(n.LastAudit),
			LastSeenAt:         parsePGTimePtr(n.LastSeenAt),
			CreatedAt:          created,
			UpdatedAt:          created,
		})
		plan.NodeInterfaces = append(plan.NodeInterfaces, extractNodeInterfaces(nid, engine, n.AWGServerConfig, clientParams, n.LastAudit, now)...)
	}
	return fallbackID
}
