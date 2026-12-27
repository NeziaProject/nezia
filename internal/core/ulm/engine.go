// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"math"
	"strings"
	"sync"
)

// Domain matching priority tiers.
const (
	PriorityNormal uint8 = 0
	PriorityCustom uint8 = 1
)

type radixNode struct {
	routeID   RouteID
	isLeaf    bool
	priority  uint8
	sourceIdx uint16
	children  map[string]*radixNode
}

// RadixEngine is a memory-efficient reversed-label domain matcher (Amnis architecture).
// MatchWithSource performs zero heap allocations per query.
type RadixEngine struct {
	mu        sync.RWMutex
	root      *radixNode
	sources   []string
	sourceMap map[string]uint16
	vpnCount  int
	bypCount  int
}

// NewRadixEngine creates an empty reversed-label domain index.
func NewRadixEngine() *RadixEngine {
	return &RadixEngine{
		root:      &radixNode{},
		sourceMap: make(map[string]uint16, 16),
	}
}

func (e *RadixEngine) internSourceLocked(source string) uint16 {
	source = strings.TrimSpace(source)
	if source == "" {
		return 0
	}
	if idx, ok := e.sourceMap[source]; ok {
		return idx
	}
	if len(e.sources) >= math.MaxUint16-1 {
		return 0
	}
	e.sources = append(e.sources, source)
	n := len(e.sources)
	if n < 0 || n > math.MaxUint16 {
		return 0
	}
	idx := uint16(n)
	e.sourceMap[source] = idx
	return idx
}

func (e *RadixEngine) lookupSourceLocked(idx uint16) string {
	if idx == 0 || int(idx) > len(e.sources) {
		return ""
	}
	return e.sources[idx-1]
}

// Add inserts domain at normal priority.
func (e *RadixEngine) Add(domain string, id RouteID, source string) {
	e.AddWithPriority(domain, id, source, PriorityNormal)
}

// AddWithPriority inserts domain with explicit priority (PriorityCustom overrides PriorityNormal).
// At equal priority, RouteBypass always wins over RouteVPN.
func (e *RadixEngine) AddWithPriority(domain string, id RouteID, source string, prio uint8) {
	e.mu.Lock()
	defer e.mu.Unlock()

	domain = strings.TrimSpace(strings.ToLower(strings.TrimSuffix(domain, ".")))
	if domain == "" || strings.HasPrefix(domain, ".") || strings.Contains(domain, "..") || !strings.Contains(domain, ".") {
		return
	}

	curr := e.root
	end := len(domain)
	segCount := 0
	for i := len(domain) - 1; i >= -1; i-- {
		if i == -1 || domain[i] == '.' {
			seg := domain[i+1 : end]
			if seg != "" {
				if curr.children == nil {
					curr.children = make(map[string]*radixNode, 1)
				}
				next, ok := curr.children[seg]
				if !ok {
					next = &radixNode{}
					curr.children[seg] = next
				}
				curr = next
				segCount++
			}
			end = i
		}
	}
	if segCount < 2 {
		return
	}
	if curr.isLeaf {
		if curr.priority > prio {
			return
		}
		if curr.priority == prio && curr.routeID == RouteBypass && id != RouteBypass {
			return
		}
		if curr.routeID == RouteBypass {
			e.bypCount--
		} else {
			e.vpnCount--
		}
	}
	curr.routeID = id
	curr.isLeaf = true
	curr.priority = prio
	if id == RouteBypass {
		e.bypCount++
	} else {
		e.vpnCount++
	}
	if srcIdx := e.internSourceLocked(source); srcIdx > 0 {
		curr.sourceIdx = srcIdx
	}
}

// Match returns the most specific RouteID matching domain (longest suffix match).
func (e *RadixEngine) Match(domain string) (RouteID, bool) {
	id, _, ok := e.MatchWithSource(domain)
	return id, ok
}

// MatchWithSource returns the matching RouteID and originating list ID (longest suffix match).
func (e *RadixEngine) MatchWithSource(domain string) (RouteID, string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if domain == "" {
		return RouteBypass, "", false
	}

	curr := e.root
	var (
		lastFoundID   RouteID
		lastSourceIdx uint16
		lastPrio      uint8
		found         bool
	)

	end := len(domain)
	for i := len(domain) - 1; i >= -1; i-- {
		if i == -1 || domain[i] == '.' {
			seg := domain[i+1 : end]
			if seg != "" {
				if curr.children == nil {
					break
				}
				next, ok := curr.children[seg]
				if !ok {
					break
				}
				curr = next
				if curr.isLeaf && shouldOverrideMatch(found, lastPrio, lastFoundID, curr.priority, curr.routeID) {
					lastFoundID = curr.routeID
					lastSourceIdx = curr.sourceIdx
					lastPrio = curr.priority
					found = true
				}
			}
			end = i
		}
	}
	if !found {
		return RouteBypass, "", false
	}
	return lastFoundID, e.lookupSourceLocked(lastSourceIdx), true
}

// Counts returns (vpnDomains, bypassDomains) indexed in this engine.
func (e *RadixEngine) Counts() (vpnDomains, bypassDomains int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.vpnCount, e.bypCount
}

func shouldOverrideMatch(found bool, prevPrio uint8, prevID RouteID, nextPrio uint8, nextID RouteID) bool {
	if !found || nextPrio > prevPrio {
		return true
	}
	if nextPrio < prevPrio {
		return false
	}
	if nextPrio == PriorityNormal && prevID == RouteBypass && nextID != RouteBypass {
		return false
	}
	return true
}
