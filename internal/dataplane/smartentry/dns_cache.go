// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package smartentry implements Nezia 2.0's declarative Mode B Smart Entry dataplane (F-05):
// a zero-dependency native Go DNS proxy (:5353 DoH/DoT with SO_MARK split-upstream & TTL/serve-stale
// cache), Amnis ULM 2.0 HTTPS fetcher with offline disk cache, and non-destructive nftables table inet brain.
package smartentry

import (
	"container/list"
	"encoding/binary"
	"sync"
	"time"
)

const (
	defaultCacheMaxEntries = 8192
	minCacheTTL            = 30 * time.Second
	maxCacheTTL            = 6 * time.Hour
	maxStaleAge            = 24 * time.Hour
)

type cacheEntry struct {
	key        string
	wire       []byte
	ips        []string
	expiresAt  time.Time
	staleUntil time.Time
	elem       *list.Element
}

type inflightCall struct {
	done chan struct{}
	wire []byte
	ips  []string
	ttl  time.Duration
	err  error
}

// DNSCache is a bounded LRU/TTL DNS cache with RFC 8767 serve-stale and singleflight deduplication.
type DNSCache struct {
	mu       sync.Mutex
	maxSize  int
	items    map[string]*cacheEntry
	order    *list.List // front = most recently used
	inflight map[string]*inflightCall
}

// NewDNSCache constructs a bounded DNS cache.
func NewDNSCache(maxSize int) *DNSCache {
	if maxSize <= 0 {
		maxSize = defaultCacheMaxEntries
	}
	return &DNSCache{
		maxSize:  maxSize,
		items:    make(map[string]*cacheEntry, min(maxSize, 512)),
		order:    list.New(),
		inflight: make(map[string]*inflightCall),
	}
}

// Get looks up key. Returns (wireCopyWithTxID, ips, freshHit, staleHit).
func (c *DNSCache) Get(key string, txID uint16) (wire []byte, ips []string, fresh, stale bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ent, ok := c.items[key]
	if !ok {
		return nil, nil, false, false
	}
	now := time.Now()
	if now.After(ent.staleUntil) {
		c.removeLocked(ent)
		return nil, nil, false, false
	}
	c.order.MoveToFront(ent.elem)
	out := make([]byte, len(ent.wire))
	copy(out, ent.wire)
	if len(out) >= 2 {
		binary.BigEndian.PutUint16(out[:2], txID)
	}
	ipsCopy := append([]string(nil), ent.ips...)
	if now.Before(ent.expiresAt) {
		return out, ipsCopy, true, false
	}
	return out, ipsCopy, false, true
}

// Set stores a wire-format DNS response with bounded TTL and RFC 8767 serve-stale window.
func (c *DNSCache) Set(key string, wire []byte, ips []string, ttl time.Duration) {
	if len(wire) < 12 {
		return
	}
	if ttl < minCacheTTL {
		ttl = minCacheTTL
	}
	if ttl > maxCacheTTL {
		ttl = maxCacheTTL
	}
	now := time.Now()
	wireCopy := make([]byte, len(wire))
	copy(wireCopy, wire)
	ipsCopy := append([]string(nil), ips...)

	c.mu.Lock()
	defer c.mu.Unlock()
	if ent, ok := c.items[key]; ok {
		ent.wire = wireCopy
		ent.ips = ipsCopy
		ent.expiresAt = now.Add(ttl)
		ent.staleUntil = now.Add(ttl + maxStaleAge)
		c.order.MoveToFront(ent.elem)
		return
	}
	if len(c.items) >= c.maxSize {
		if oldest := c.order.Back(); oldest != nil {
			c.removeLocked(oldest.Value.(*cacheEntry))
		}
	}
	ent := &cacheEntry{
		key:        key,
		wire:       wireCopy,
		ips:        ipsCopy,
		expiresAt:  now.Add(ttl),
		staleUntil: now.Add(ttl + maxStaleAge),
	}
	ent.elem = c.order.PushFront(ent)
	c.items[key] = ent
}

// Do deduplicates concurrent upstream resolutions for identical (qname, qtype, route) keys.
func (c *DNSCache) Do(key string, txID uint16, fn func() ([]byte, []string, time.Duration, error)) (wire []byte, ips []string, err error) {
	c.mu.Lock()
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		if call.err != nil {
			return nil, nil, call.err
		}
		out := make([]byte, len(call.wire))
		copy(out, call.wire)
		if len(out) >= 2 {
			binary.BigEndian.PutUint16(out[:2], txID)
		}
		return out, append([]string(nil), call.ips...), nil
	}
	call := &inflightCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		close(call.done)
		c.mu.Unlock()
	}()

	call.wire, call.ips, call.ttl, call.err = fn()
	if call.err == nil && isCacheableDNSResponse(call.wire) {
		c.Set(key, call.wire, call.ips, call.ttl)
	}

	if call.err != nil {
		return nil, nil, call.err
	}
	out := make([]byte, len(call.wire))
	copy(out, call.wire)
	if len(out) >= 2 {
		binary.BigEndian.PutUint16(out[:2], txID)
	}
	return out, append([]string(nil), call.ips...), nil
}

// isCacheableDNSResponse rejects SERVFAIL (2), REFUSED (5), FORMERR (1), NOTIMP (4),
// and truncated (TC=1) responses so transient upstream failures never poison the cache (H-14).
func isCacheableDNSResponse(wire []byte) bool {
	if len(wire) < 12 {
		return false
	}
	flags := binary.BigEndian.Uint16(wire[2:4])
	if flags&0x0200 != 0 { // TC (Truncated) bit
		return false
	}
	rcode := flags & 0x000F
	return rcode == 0 || rcode == 3 // NOERROR or NXDOMAIN only
}

// Clear flushes all cached DNS responses (called whenever ULM routing lists change).
func (c *DNSCache) Clear() {
	c.mu.Lock()
	c.items = make(map[string]*cacheEntry, 128)
	c.order.Init()
	c.mu.Unlock()
}

func (c *DNSCache) removeLocked(ent *cacheEntry) {
	delete(c.items, ent.key)
	if ent.elem != nil {
		c.order.Remove(ent.elem)
	}
}
