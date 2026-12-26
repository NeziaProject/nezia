// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"fmt"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

type stepKind string

const (
	stepNone            stepKind = ""
	stepRequestLabel    stepKind = "request_label"
	stepTicketText      stepKind = "ticket_text"
	stepTicketReply     stepKind = "ticket_reply"
	stepRejectReason    stepKind = "reject_reason"
	stepTransferPeer    stepKind = "transfer_peer"
	stepAdminCreatePeer stepKind = "admin_create_peer"
	stepAdminPeerSearch stepKind = "admin_peer_search"
	stepUserMaxConfigs  stepKind = "user_max_configs"
	stepPeerRename      stepKind = "peer_rename"
)

const (
	contourBot   = "bot"
	cbAdmMenu    = "adm:menu"
	cbAdmPeers   = "adm:peers"
	cbAdmUsers   = "adm:users"
	cbAdmInbox   = "adm:inbox"
	cbAdmInvites = "adm:invites"
)

const (
	defaultStateTTL    = 15 * time.Minute
	antiSpamCooldown   = 60 * time.Second
	cooldownActionReq  = "request"
	cooldownActionTick = "ticket"
)

type userStep struct {
	Kind          stepKind
	DeviceType    domain.DeviceType
	InterfaceName string
	TunnelMode    string
	Category      string
	TargetID      string
	NodeID        string
	ExpiresAt     time.Time
}

type stateStore struct {
	mu         sync.Mutex
	steps      map[int64]userStep
	cooldowns  map[string]time.Time
	clientMode map[int64]bool
	ttl        time.Duration
}

func newStateStore() *stateStore {
	return &stateStore{
		steps:      make(map[int64]userStep),
		cooldowns:  make(map[string]time.Time),
		clientMode: make(map[int64]bool),
		ttl:        defaultStateTTL,
	}
}

func (s *stateStore) IsClientMode(tgID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientMode[tgID]
}

func (s *stateStore) SetClientMode(tgID int64, enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if enabled {
		s.clientMode[tgID] = true
		return
	}
	delete(s.clientMode, tgID)
}

func (s *stateStore) Set(tgID int64, st *userStep) {
	if st == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	cp := *st
	cp.ExpiresAt = now.Add(s.ttl)
	s.steps[tgID] = cp
	if len(s.steps) > 128 {
		for k := range s.steps {
			if now.After(s.steps[k].ExpiresAt) {
				delete(s.steps, k)
			}
		}
	}
}

func (s *stateStore) Get(tgID int64) (userStep, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.steps[tgID]
	if !ok {
		return userStep{}, false
	}
	if time.Now().UTC().After(st.ExpiresAt) {
		delete(s.steps, tgID)
		return userStep{}, false
	}
	return st, true
}

func (s *stateStore) Clear(tgID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.steps, tgID)
}

// CheckCooldown returns remaining wait duration if action was triggered within window.
func (s *stateStore) CheckCooldown(tgID int64, action string, window time.Duration) time.Duration {
	if window <= 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fmt.Sprintf("%d:%s", tgID, action)
	now := time.Now().UTC()
	if prev, ok := s.cooldowns[key]; ok {
		if rem := window - now.Sub(prev); rem > 0 {
			return rem
		}
	}
	return 0
}

// MarkCooldown records the action timestamp for anti-spam throttling.
func (s *stateStore) MarkCooldown(tgID int64, action string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	key := fmt.Sprintf("%d:%s", tgID, action)
	s.cooldowns[key] = now
	if len(s.cooldowns) > 256 {
		for k, ts := range s.cooldowns {
			if now.Sub(ts) > 10*time.Minute {
				delete(s.cooldowns, k)
			}
		}
	}
}
