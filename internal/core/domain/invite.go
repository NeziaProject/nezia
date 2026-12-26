// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import "time"

// Invite represents a shareable onboarding link that provisions a VPN peer
// via Telegram deep-link (/start inv_<code>) or public web page (/invite/<code>).
type Invite struct {
	ID                string     `json:"id"`
	Code              string     `json:"code"`
	Label             string     `json:"label"`
	NodeID            string     `json:"node_id,omitempty"`
	InterfaceName     string     `json:"interface_name,omitempty"`
	DeviceType        DeviceType `json:"device_type"`
	TunnelMode        string     `json:"tunnel_mode"`
	PeerExpiryDays    int        `json:"peer_expiry_days"`
	MaxUses           int        `json:"max_uses"`
	UsedCount         int        `json:"used_count"`
	MaxConfigsPerUser *int       `json:"max_configs_per_user,omitempty"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	CreatedBy         string     `json:"created_by,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// IsUsable reports whether the invite can still accept at least one new redemption at now.
func (inv *Invite) IsUsable(now time.Time) bool {
	if inv == nil || inv.RevokedAt != nil {
		return false
	}
	if inv.ExpiresAt != nil && !inv.ExpiresAt.After(now) {
		return false
	}
	if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
		return false
	}
	return true
}

// InviteRedemption records a successful invite claim linking a user and provisioned peer.
type InviteRedemption struct {
	ID         string    `json:"id"`
	InviteID   string    `json:"invite_id"`
	UserID     string    `json:"user_id"`
	PeerID     string    `json:"peer_id"`
	UserLabel  string    `json:"user_label,omitempty"`
	PeerName   string    `json:"peer_name,omitempty"`
	RedeemedAt time.Time `json:"redeemed_at"`
}
