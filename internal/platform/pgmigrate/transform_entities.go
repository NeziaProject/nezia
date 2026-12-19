// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func transformPeers(
	src []V1VPNConfig,
	now time.Time,
	plan *V2Plan,
	userByTG map[int64]string,
	knownUsers map[string]bool,
	nodeByV1ID map[int64]string,
	nodeIfaceByV1ID map[int64]string,
	fallbackNodeID string,
	peerByV1ID map[int64]string,
	peerNodeByV1ID map[int64]string,
) {
	for i := range src {
		c := &src[i]
		uid := resolveUserID(c.UserUUID, c.UserID, userByTG, knownUsers)
		if uid == "" {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped orphan vpn_config id=%d (user_id=%d not found)", c.ID, c.UserID))
			continue
		}
		nid, iface := resolvePeerNode(c.NodeID, nodeByV1ID, nodeIfaceByV1ID, fallbackNodeID)
		if nid == "" {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped orphan vpn_config id=%d (no target node)", c.ID))
			continue
		}
		pid := deterministicUUID("peer", strconv.FormatInt(c.ID, 10))
		peerByV1ID[c.ID] = pid
		peerNodeByV1ID[c.ID] = nid

		proto := domain.ProtocolAWG
		if c.VLESSCreatedAt != nil && strings.TrimSpace(deref(c.PublicKey)) == "" {
			proto = domain.ProtocolXray
		}
		name := strings.TrimSpace(deref(c.CustomName))
		if name == "" {
			name = strings.TrimSpace(c.ProfileName)
		}
		if name == "" {
			name = fmt.Sprintf("Config #%d", c.ID)
		}
		vpnURI := strings.TrimSpace(deref(c.VPNURI))
		var pendingGen int64
		if c.PendingGeneration != nil {
			pendingGen = *c.PendingGeneration
		}
		created := parsePGTime(c.AWGCreatedAt, parsePGTime(c.VLESSCreatedAt, now))
		plan.Peers = append(plan.Peers, domain.Peer{
			ID:                pid,
			UserID:            uid,
			NodeID:            nid,
			InterfaceName:     iface,
			Protocol:          proto,
			ClientID:          strings.TrimSpace(c.ClientID),
			Name:              name,
			Status:            mapPeerStatus(c.Status),
			Origin:            domain.PeerOriginManaged,
			DeviceType:        domain.DeviceStandard,
			PublicKey:         strings.TrimSpace(deref(c.PublicKey)),
			PresharedKey:      strings.TrimSpace(deref(c.PresharedKey)),
			AllowedIPs:        strings.TrimSpace(deref(c.AllowedIPs)),
			VPNURI:            vpnURI,
			RawConf:           extractRawConfFromURI(vpnURI),
			PendingGeneration: pendingGen,
			TrafficRx:         c.TrafficRx,
			TrafficTx:         c.TrafficTx,
			LastRxCount:       c.LastRxCount,
			LastTxCount:       c.LastTxCount,
			LastHandshakeAt:   parsePGTimePtr(c.LastHandshake),
			ExpiresAt:         parsePGTimePtr(c.ExpiresAt),
			CreatedAt:         created,
			UpdatedAt:         created,
		})
	}
}

func transformDeliveryTokens(src []V1DeliveryToken, now time.Time, plan *V2Plan, peerByV1ID map[int64]string) {
	for i := range src {
		t := &src[i]
		pid, ok := peerByV1ID[t.ConfigID]
		if !ok {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped orphan delivery_token id=%s (config_id=%d)", t.ID, t.ConfigID))
			continue
		}
		id := strings.TrimSpace(t.ID)
		if id == "" {
			id = deterministicUUID("delivery_token", t.TokenHash)
		}
		plan.DeliveryTokens = append(plan.DeliveryTokens, domain.DeliveryToken{
			ID:             id,
			PeerID:         pid,
			TokenHash:      strings.TrimSpace(t.TokenHash),
			CreatedBy:      strconv.FormatInt(t.CreatedByAdminID, 10),
			ExpiresAt:      parsePGTimePtr(t.ExpiresAt),
			RevokedAt:      parsePGTimePtr(t.RevokedAt),
			AccessCount:    t.AccessCount,
			LastAccessedAt: parsePGTimePtr(t.LastAccessedAt),
			CreatedAt:      parsePGTime(t.CreatedAt, now),
		})
	}
}

func transformRelays(src []V1RelayForward, now time.Time, plan *V2Plan, nodeByV1ID map[int64]string) {
	for i := range src {
		r := &src[i]
		targetID, ok := nodeByV1ID[r.TargetNodeID]
		if !ok {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped orphan relay_forward id=%d (target_node_id=%d)", r.ID, r.TargetNodeID))
			continue
		}
		var relayNodeID *string
		if r.RelayNodeID != nil {
			if mapped, found := nodeByV1ID[*r.RelayNodeID]; found {
				relayNodeID = &mapped
			}
		}
		proto := domain.RelayProtoUDP
		if strings.EqualFold(strings.TrimSpace(r.Protocol), "tcp") {
			proto = domain.RelayProtoTCP
		}
		created := parsePGTime(r.CreatedAt, now)
		plan.Relays = append(plan.Relays, domain.RelayForward{
			ID:           deterministicUUID("relay", strconv.FormatInt(r.ID, 10)),
			RelayNodeID:  relayNodeID,
			TargetNodeID: targetID,
			Protocol:     proto,
			ListenHost:   strings.TrimSpace(r.ListenHost),
			ListenPort:   r.ListenPort,
			TargetPort:   r.TargetPort,
			Region:       strings.TrimSpace(r.Region),
			Label:        strings.TrimSpace(r.Label),
			IsDefault:    r.IsDefault,
			Enabled:      r.Enabled,
			RxBytes:      r.BytesIn,
			TxBytes:      r.BytesOut,
			LastRxBytes:  r.LastBytesIn,
			LastTxBytes:  r.LastBytesOut,
			Packets:      r.PacketsIn + r.PacketsOut,
			CreatedAt:    created,
			UpdatedAt:    created,
		})
	}
}

func transformRequests(src []V1VPNRequest, now time.Time, plan *V2Plan, userByTG map[int64]string, knownUsers map[string]bool) {
	for i := range src {
		r := &src[i]
		uid := resolveUserID(r.UserUUID, r.UserID, userByTG, knownUsers)
		if uid == "" {
			continue
		}
		proto := domain.ProtocolAWG
		if strings.Contains(strings.ToLower(r.Protocol), "xray") {
			proto = domain.ProtocolXray
		}
		status := domain.RequestPending
		switch strings.ToLower(strings.TrimSpace(r.Status)) {
		case "completed", "approved":
			status = domain.RequestApproved
		case "rejected":
			status = domain.RequestRejected
		}
		created := parsePGTime(r.RequestedAt, now)
		plan.Requests = append(plan.Requests, domain.VPNRequest{
			ID:         deterministicUUID("request", strconv.FormatInt(r.ID, 10)),
			UserID:     uid,
			Protocol:   proto,
			DeviceType: domain.DeviceStandard,
			Label:      strings.TrimSpace(deref(r.RequestedName)),
			Status:     status,
			CreatedAt:  created,
			UpdatedAt:  created,
		})
	}
}

func transformTickets(
	tickets []V1Ticket,
	msgs []V1TicketMessage,
	now time.Time,
	plan *V2Plan,
	userByTG map[int64]string,
	knownUsers map[string]bool,
) {
	ticketByV1ID := make(map[int64]string, len(tickets))
	ticketOwnerTG := make(map[int64]int64, len(tickets))
	for i := range tickets {
		t := &tickets[i]
		uid := resolveUserID(t.UserUUID, t.UserID, userByTG, knownUsers)
		if uid == "" {
			continue
		}
		tid := deterministicUUID("ticket", strconv.FormatInt(t.ID, 10))
		ticketByV1ID[t.ID] = tid
		ticketOwnerTG[t.ID] = t.UserID
		status := domain.TicketOpen
		if strings.EqualFold(strings.TrimSpace(t.Status), "closed") {
			status = domain.TicketClosed
		}
		cat := strings.TrimSpace(deref(t.Category))
		if cat == "" {
			cat = "general"
		}
		created := parsePGTime(t.CreatedAt, now)
		updated := parsePGTime(t.UpdatedAt, created)
		plan.Tickets = append(plan.Tickets, domain.Ticket{
			ID:        tid,
			UserID:    uid,
			Category:  cat,
			Subject:   strings.TrimSpace(t.Topic),
			Status:    status,
			CreatedAt: created,
			UpdatedAt: updated,
		})
	}
	for i := range msgs {
		m := &msgs[i]
		tid, ok := ticketByV1ID[m.TicketID]
		if !ok {
			continue
		}
		sender := "admin"
		if m.SenderID == ticketOwnerTG[m.TicketID] {
			sender = "user"
		}
		plan.TicketMessages = append(plan.TicketMessages, domain.TicketMessage{
			ID:        deterministicUUID("ticket_msg", strconv.FormatInt(m.ID, 10)),
			TicketID:  tid,
			Sender:    sender,
			Body:      m.Text,
			CreatedAt: parsePGTime(m.CreatedAt, now),
		})
	}
}
