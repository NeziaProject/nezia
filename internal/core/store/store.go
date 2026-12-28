// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package store defines narrow, database-agnostic persistence contracts (DIP).
package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// UserStore manages channel-independent user accounts.
type UserStore interface {
	CreateUser(ctx context.Context, u *domain.User) error
	GetUserByID(ctx context.Context, id string) (*domain.User, error)
	GetUserByTelegramID(ctx context.Context, tgID int64) (*domain.User, error)
	GetUserByAPIKeyHash(ctx context.Context, keyHash string) (*domain.User, error)
	ListUsers(ctx context.Context, query string, limit, offset int) ([]domain.User, int, error)
	UpdateUser(ctx context.Context, u *domain.User) error
	DeleteUser(ctx context.Context, id string) error
}

// AuthStore manages Web Admin accounts, sessions, setup tokens, TOTP replay, and Bot OTP.
type AuthStore interface {
	CountAdmins(ctx context.Context) (int, error)
	CreateAdmin(ctx context.Context, a *domain.AdminAccount) error
	GetAdminByID(ctx context.Context, id string) (*domain.AdminAccount, error)
	GetAdminByUsername(ctx context.Context, username string) (*domain.AdminAccount, error)
	GetAdminByTelegramID(ctx context.Context, tgID int64) (*domain.AdminAccount, error)
	UpdateAdmin(ctx context.Context, a *domain.AdminAccount) error

	CreateSession(ctx context.Context, s *domain.WebSession) error
	GetSessionByTokenHash(ctx context.Context, hash string) (*domain.WebSession, error)
	ListSessionsByAdmin(ctx context.Context, adminID string) ([]domain.WebSession, error)
	TouchSession(ctx context.Context, id string, seen time.Time) error
	DeleteSession(ctx context.Context, id string) error
	DeleteSessionsByAdmin(ctx context.Context, adminID string) error
	PruneExpiredSessions(ctx context.Context, now time.Time) (int64, error)

	CreateSetupToken(ctx context.Context, t *domain.SetupToken) error
	ConsumeSetupToken(ctx context.Context, tokenHash string, now time.Time) error

	RecordTOTPReplay(ctx context.Context, scopeHash, code string, expiresAt time.Time) error

	CreateBotOTP(ctx context.Context, c *domain.BotOTPChallenge) error
	GetBotOTPByID(ctx context.Context, id string) (*domain.BotOTPChallenge, error)
	GetBotOTPByCodeHash(ctx context.Context, hash string) (*domain.BotOTPChallenge, error)
	UpdateBotOTPStatus(ctx context.Context, id string, status domain.BotOTPStatus) error
}

// NodeStore manages fleet nodes, multi-interfaces, and L4 relay forwards.
type NodeStore interface {
	CreateNode(ctx context.Context, n *domain.Node) error
	GetNodeByID(ctx context.Context, id string) (*domain.Node, error)
	GetNodeByName(ctx context.Context, name string) (*domain.Node, error)
	GetNodeByTokenHash(ctx context.Context, tokenHash string) (*domain.Node, error)
	ListNodes(ctx context.Context) ([]domain.Node, error)
	UpdateNode(ctx context.Context, n *domain.Node) error
	UpdateNodeReport(ctx context.Context, nodeID string, status domain.NodeStatus, reportedGen int64, lastAudit json.RawMessage, lastSeen time.Time) error
	UpdateNodeStatus(ctx context.Context, nodeID string, status domain.NodeStatus) error
	BumpNodeGeneration(ctx context.Context, nodeID string) (int64, error)
	DeleteNode(ctx context.Context, id string) error

	UpsertNodeInterface(ctx context.Context, iface *domain.NodeInterface) error
	ListNodeInterfaces(ctx context.Context, nodeID string) ([]domain.NodeInterface, error)
	PruneNodeInterfaces(ctx context.Context, nodeID string, activeNames []string) error

	CreateRelay(ctx context.Context, r *domain.RelayForward) error
	GetRelayByID(ctx context.Context, id string) (*domain.RelayForward, error)
	ListRelays(ctx context.Context, targetNodeID string) ([]domain.RelayForward, error)
	UpdateRelay(ctx context.Context, r *domain.RelayForward) error
	DeleteRelay(ctx context.Context, id string) error
}

// PeerFilter filters peer list queries.
type PeerFilter struct {
	NodeID        string
	UserID        string
	InterfaceName string
	Status        domain.PeerStatus
	Query         string
	Limit         int
	Offset        int
}

// PeerStore manages VPN peers and revocable /sub/<token> links.
type PeerStore interface {
	CreatePeer(ctx context.Context, p *domain.Peer) error
	GetPeerByID(ctx context.Context, id string) (*domain.Peer, error)
	GetPeerByNodeClientID(ctx context.Context, nodeID, clientID string) (*domain.Peer, error)
	ListPeers(ctx context.Context, f *PeerFilter) ([]domain.Peer, int, error)
	ListUsedAllowedIPs(ctx context.Context, nodeID, ifaceName string) ([]string, error)
	UpdatePeer(ctx context.Context, p *domain.Peer) error
	DeletePeer(ctx context.Context, id string) error
	AddPeerMonthlyTraffic(ctx context.Context, peerID, month string, deltaRx, deltaTx int64) error
	ListPeerMonthlyTraffic(ctx context.Context, month string) (map[string]domain.TrafficTotals, error)
	ListUserMonthlyTraffic(ctx context.Context, month string) (map[string]domain.TrafficTotals, error)

	CreateDeliveryToken(ctx context.Context, t *domain.DeliveryToken) error
	GetDeliveryTokenByHash(ctx context.Context, hash string) (*domain.DeliveryToken, error)
	GetActiveDeliveryTokenByPeer(ctx context.Context, peerID string) (*domain.DeliveryToken, error)
	TouchDeliveryToken(ctx context.Context, id string, at time.Time) error
	RevokeDeliveryTokensByPeer(ctx context.Context, peerID string, at time.Time) (int64, error)
}

// SupportStore manages VPN requests and support ticket threads.
type SupportStore interface {
	CreateRequest(ctx context.Context, r *domain.VPNRequest) error
	GetRequestByID(ctx context.Context, id string) (*domain.VPNRequest, error)
	ListRequests(ctx context.Context, status domain.RequestStatus, limit, offset int) ([]domain.VPNRequest, error)
	UpdateRequest(ctx context.Context, r *domain.VPNRequest) error

	CreateTicket(ctx context.Context, t *domain.Ticket, firstMsg *domain.TicketMessage) error
	GetTicketByID(ctx context.Context, id string) (*domain.Ticket, error)
	ListTickets(ctx context.Context, userID string, status domain.TicketStatus, limit, offset int) ([]domain.Ticket, error)
	AddTicketMessage(ctx context.Context, msg *domain.TicketMessage) error
	UpdateTicketStatus(ctx context.Context, id string, status domain.TicketStatus) error
}

// OpsStore manages telemetry snapshots, fleet events, audit logs, settings, and backups.
type OpsStore interface {
	InsertTrafficSnapshot(ctx context.Context, s *domain.TrafficSnapshot) error
	ListTrafficSnapshots(ctx context.Context, nodeID string, since time.Time) ([]domain.TrafficSnapshot, error)

	InsertFleetEvent(ctx context.Context, e *domain.FleetEvent) error
	ListFleetEvents(ctx context.Context, nodeID string, limit int) ([]domain.FleetEvent, error)

	InsertAuditLog(ctx context.Context, a *domain.AuditLog) error
	ListAuditLogs(ctx context.Context, action string, limit, offset int) ([]domain.AuditLog, int, error)

	GetSetting(ctx context.Context, key string) (*domain.SystemSetting, error)
	ListSettings(ctx context.Context) ([]domain.SystemSetting, error)
	UpsertSetting(ctx context.Context, s *domain.SystemSetting) error

	Backup(ctx context.Context, destPath string) error
	Close() error
}

// InviteStore manages shareable VPN onboarding invites and redemption logs.
type InviteStore interface {
	CreateInvite(ctx context.Context, inv *domain.Invite) error
	GetInviteByID(ctx context.Context, id string) (*domain.Invite, error)
	GetInviteByCode(ctx context.Context, code string) (*domain.Invite, error)
	ListInvites(ctx context.Context, limit int) ([]domain.Invite, error)
	RevokeInvite(ctx context.Context, id string, at time.Time) error
	DeleteInvite(ctx context.Context, id string) error
	FindRedemptionByInviteUser(ctx context.Context, inviteID, userID string) (*domain.InviteRedemption, error)
	TryClaimInviteSlot(ctx context.Context, inviteID string, now time.Time) error
	ReleaseInviteSlot(ctx context.Context, inviteID string) error
	RecordInviteRedemption(ctx context.Context, r *domain.InviteRedemption) error
	ListInviteRedemptions(ctx context.Context, inviteID string, limit int) ([]domain.InviteRedemption, error)
}

// Store composes all Nezia 2.0 persistence contracts.
type Store interface {
	UserStore
	AuthStore
	NodeStore
	PeerStore
	SupportStore
	OpsStore
	InviteStore
}
