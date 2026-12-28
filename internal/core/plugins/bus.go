// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package plugins provides the out-of-process Open-Core event seam (ADR-0002)
// and in-process pub/sub fan-out for SSE streams, Telegram alerts, and external webhooks.
package plugins

import (
	"encoding/json"
	"sync"
	"time"
)

// Event represents a domain lifecycle notification emitted by core services.
type Event struct {
	Type      string          `json:"type"`
	NodeID    string          `json:"node_id,omitempty"`
	ActorID   string          `json:"actor_id,omitempty"`
	TargetID  string          `json:"target_id,omitempty"`
	Severity  string          `json:"severity,omitempty"`
	Message   string          `json:"message,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
}

// Bus is a bounded, non-blocking fan-out event bus for SSE, bot alerts, and plugins.
type Bus struct {
	mu   sync.RWMutex
	subs map[uint64]chan Event
	seq  uint64
}

// NewBus constructs a new domain Event Bus.
func NewBus() *Bus {
	return &Bus{subs: make(map[uint64]chan Event)}
}

// Subscribe registers a buffered event channel and returns an unsubscribe closure.
func (b *Bus) Subscribe(bufSize int) (ch <-chan Event, unsubscribe func()) {
	if bufSize <= 0 {
		bufSize = 32
	}
	c := make(chan Event, bufSize)
	b.mu.Lock()
	b.seq++
	id := b.seq
	b.subs[id] = c
	b.mu.Unlock()

	return c, func() {
		b.mu.Lock()
		if sub, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(sub)
		}
		b.mu.Unlock()
	}
}

// Publish broadcasts ev to all active subscribers without blocking slow consumers.
func (b *Bus) Publish(ev *Event) {
	if b == nil || ev == nil {
		return
	}
	copyEv := *ev
	if copyEv.Timestamp.IsZero() {
		copyEv.Timestamp = time.Now().UTC()
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- copyEv:
		default:
		}
	}
}
