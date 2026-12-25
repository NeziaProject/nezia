// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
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
)

const (
	contourBot = "bot"
	cbAdmMenu  = "adm:menu"
	cbAdmPeers = "adm:peers"
)

const defaultStateTTL = 15 * time.Minute

type userStep struct {
	Kind       stepKind
	DeviceType domain.DeviceType
	Category   string
	TargetID   string
	NodeID     string
	ExpiresAt  time.Time
}

type stateStore struct {
	mu    sync.Mutex
	steps map[int64]userStep
	ttl   time.Duration
}

func newStateStore() *stateStore {
	return &stateStore{
		steps: make(map[int64]userStep),
		ttl:   defaultStateTTL,
	}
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
		for k, v := range s.steps {
			if now.After(v.ExpiresAt) {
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
