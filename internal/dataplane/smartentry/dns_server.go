// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/NeziaProject/nezia/internal/core/ulm"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	defaultDNSListenAddr = ":5353"
	dnsWorkers           = 24
	recentQueriesCap     = 40
)

// DNSServer is Nezia's embedded zero-dependency Go DNS proxy for Mode B Smart Entry (F-05).
// It matches queries against an atomic ULM RadixEngine, routes VPN domains via SO_MARK=0x10 DoH/DoT,
// caches responses with RFC 8767 serve-stale, and synchronously injects IPv4s into @vpn_dst before replying.
type DNSServer struct {
	log       *slog.Logger
	cache     *DNSCache
	injector  IPSetInjector
	engine    atomic.Pointer[ulm.RadixEngine]
	direct    UpstreamExchanger
	vpn       UpstreamExchanger
	blockAAAA atomic.Bool

	mu      sync.Mutex
	listen  string
	running bool
	udpConn *net.UDPConn
	tcpLn   *net.TCPListener
	stopCh  chan struct{}
	wg      sync.WaitGroup
	recent  []agentv1.DNSQueryEvent

	queriesTotal atomic.Int64
	cacheHits    atomic.Int64
	vpnHits      atomic.Int64
}

// NewDNSServer constructs an embedded Smart Entry DNS server.
func NewDNSServer(direct, vpn UpstreamExchanger, injector IPSetInjector, log *slog.Logger) *DNSServer {
	s := &DNSServer{
		log:      log,
		cache:    NewDNSCache(defaultCacheMaxEntries),
		injector: injector,
		direct:   direct,
		vpn:      vpn,
		listen:   defaultDNSListenAddr,
	}
	s.engine.Store(ulm.NewRadixEngine())
	s.blockAAAA.Store(true)
	return s
}

// SwapEngine atomically replaces the ULM RadixEngine (0 ms downtime) and flushes stale cache entries.
func (s *DNSServer) SwapEngine(eng *ulm.RadixEngine) {
	if eng == nil {
		eng = ulm.NewRadixEngine()
	}
	s.engine.Store(eng)
	s.cache.Clear()
}

// SetBlockVPNAAAA toggles synthetic empty NOERROR replies for AAAA queries on VPN-routed domains.
func (s *DNSServer) SetBlockVPNAAAA(enabled bool) { s.blockAAAA.Store(enabled) }

// Start binds UDP and TCP listeners on listenAddr (default :5353) and launches workers.
func (s *DNSServer) Start(listenAddr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	if strings.TrimSpace(listenAddr) != "" {
		s.listen = strings.TrimSpace(listenAddr)
	}
	udpAddr, err := net.ResolveUDPAddr("udp", s.listen)
	if err != nil {
		return fmt.Errorf("resolve dns listen %s: %w", s.listen, err)
	}
	uc, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("listen udp %s: %w", s.listen, err)
	}
	bound := uc.LocalAddr().(*net.UDPAddr)
	tl, err := net.ListenTCP("tcp", &net.TCPAddr{IP: bound.IP, Port: bound.Port})
	if err != nil {
		_ = uc.Close()
		return fmt.Errorf("listen tcp %s: %w", bound.String(), err)
	}
	s.udpConn, s.tcpLn = uc, tl
	s.listen = bound.String()
	s.stopCh = make(chan struct{})
	s.running = true

	stopCh := s.stopCh
	for range dnsWorkers {
		s.wg.Go(func() { s.udpLoop(uc, stopCh) })
	}
	s.wg.Go(func() { s.tcpLoop(tl, stopCh) })
	return nil
}

// Stop shuts down UDP/TCP listeners cleanly.
func (s *DNSServer) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopCh)
	_ = s.udpConn.Close()
	_ = s.tcpLn.Close()
	s.mu.Unlock()
	s.wg.Wait()
}

// ListenAddr returns the active bound address.
func (s *DNSServer) ListenAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listen
}

// Running reports whether the embedded DNS proxy is active.
func (s *DNSServer) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Stats returns (queriesTotal, cacheHitPct, recentQueries).
func (s *DNSServer) Stats() (total int64, hitPct float64, recent []agentv1.DNSQueryEvent) {
	total = s.queriesTotal.Load()
	hits := s.cacheHits.Load()
	if total > 0 {
		hitPct = float64(hits) * 100 / float64(total)
	}
	s.mu.Lock()
	recent = append([]agentv1.DNSQueryEvent(nil), s.recent...)
	s.mu.Unlock()
	return total, hitPct, recent
}

// HandleQuery processes one raw wire-format DNS query and returns the wire-format reply.
func (s *DNSServer) HandleQuery(ctx context.Context, query []byte) ([]byte, error) {
	var p dnsmessage.Parser
	hdr, err := p.Start(query)
	if err != nil || hdr.Response {
		return nil, fmt.Errorf("invalid dns query: %w", err)
	}
	q, err := p.Question()
	if err != nil {
		return nil, err
	}
	s.queriesTotal.Add(1)
	domain := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	routeID, listName, matched := s.engine.Load().MatchWithSource(domain)
	isVPN := matched && routeID == ulm.RouteVPN
	if isVPN {
		s.vpnHits.Add(1)
	}

	// Prevent IPv6 leaks & Happy Eyeballs stalls on VPN-routed domains when IPv6 VPN is absent.
	if isVPN && s.blockAAAA.Load() && q.Type == dnsmessage.TypeAAAA {
		return packEmptyNoError(hdr, &q)
	}

	routeTag := "direct"
	if isVPN {
		routeTag = "vpn"
	} else if matched && routeID == ulm.RouteBypass {
		routeTag = "bypass"
	}
	cacheKey := fmt.Sprintf("%s|%d|%s", domain, q.Type, routeTag)
	start := time.Now()

	if wire, ips, fresh, stale := s.cache.Get(cacheKey, hdr.ID); fresh {
		s.cacheHits.Add(1)
		if isVPN && s.injector != nil && len(ips) > 0 {
			_ = s.injector.InjectIPs(ctx, ips, defaultDynamicIPTimeout)
		}
		s.recordEvent(domain, routeTag, listName, "cache", ips, time.Since(start))
		return wire, nil
	} else if stale {
		// Serve-stale fallback if upstream fails below.
		up := s.direct
		if isVPN && s.vpn != nil {
			up = s.vpn
		}
		resp, resolvedIPs, upErr := s.resolveAndInject(ctx, cacheKey, hdr.ID, query, up, isVPN)
		if upErr == nil {
			s.recordEvent(domain, routeTag, listName, "upstream", resolvedIPs, time.Since(start))
			return resp, nil
		}
		if isVPN && s.injector != nil && len(ips) > 0 {
			_ = s.injector.InjectIPs(ctx, ips, defaultDynamicIPTimeout)
		}
		s.recordEvent(domain, routeTag, listName, "stale", ips, time.Since(start))
		return wire, nil
	}

	up := s.direct
	if isVPN && s.vpn != nil {
		up = s.vpn
	}
	resp, ips, err := s.resolveAndInject(ctx, cacheKey, hdr.ID, query, up, isVPN)
	if err != nil {
		return nil, err
	}
	s.recordEvent(domain, routeTag, listName, "upstream", ips, time.Since(start))
	return resp, nil
}

func (s *DNSServer) resolveAndInject(ctx context.Context, cacheKey string, txID uint16, query []byte, up UpstreamExchanger, isVPN bool) (resp []byte, ips []string, err error) {
	resp, ips, err = s.cache.Do(cacheKey, txID, func() ([]byte, []string, time.Duration, error) {
		raw, _, exErr := up.Exchange(ctx, query, txID)
		if exErr != nil {
			return nil, nil, 0, exErr
		}
		parsedIPs, minTTL := extractAAndTTL(raw)
		return raw, parsedIPs, minTTL, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if isVPN && s.injector != nil && len(ips) > 0 {
		_ = s.injector.InjectIPs(ctx, ips, defaultDynamicIPTimeout)
	}
	return resp, ips, nil
}
