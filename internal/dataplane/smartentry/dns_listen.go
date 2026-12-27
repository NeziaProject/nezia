// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Start binds UDP and TCP listeners on a single listenAddr (default 127.0.0.1:5353).
func (s *DNSServer) Start(listenAddr string) error {
	addr := strings.TrimSpace(listenAddr)
	if addr == "" {
		addr = defaultDNSListenAddr
	}
	return s.StartAddrs([]string{addr})
}

// EnsureListening starts or cleanly rebinds the DNS listeners when target addresses change (P1-3).
func (s *DNSServer) EnsureListening(addrs []string) error {
	clean := normalizeListenAddrs(addrs)
	s.mu.Lock()
	same := s.running && slices.Equal(s.listenAddrs, clean)
	s.mu.Unlock()
	if same {
		return nil
	}
	s.Stop()
	return s.StartAddrs(clean)
}

// StartAddrs binds UDP and TCP listeners strictly on the given addresses (e.g. 127.0.0.1:5353 + client AWG IPs),
// preventing unintended WAN exposure of embedded DNS (P1-3).
func (s *DNSServer) StartAddrs(addrs []string) error {
	clean := normalizeListenAddrs(addrs)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}

	var (
		udpConns []*net.UDPConn
		tcpLns   []*net.TCPListener
		boundStr []string
	)
	closeAll := func() {
		for _, c := range udpConns {
			_ = c.Close()
		}
		for _, l := range tcpLns {
			_ = l.Close()
		}
	}

	for _, addr := range clean {
		udpAddr, err := net.ResolveUDPAddr("udp", addr)
		if err != nil {
			closeAll()
			return fmt.Errorf("resolve dns listen %s: %w", addr, err)
		}
		uc, err := net.ListenUDP("udp", udpAddr)
		if err != nil {
			closeAll()
			return fmt.Errorf("listen udp %s: %w", addr, err)
		}
		bound := uc.LocalAddr().(*net.UDPAddr)
		tl, err := net.ListenTCP("tcp", &net.TCPAddr{IP: bound.IP, Port: bound.Port})
		if err != nil {
			_ = uc.Close()
			closeAll()
			return fmt.Errorf("listen tcp %s: %w", bound.String(), err)
		}
		udpConns = append(udpConns, uc)
		tcpLns = append(tcpLns, tl)
		boundStr = append(boundStr, bound.String())
	}

	s.udpConns = udpConns
	s.tcpLns = tcpLns
	s.listenAddrs = clean
	s.listen = strings.Join(boundStr, ",")
	s.stopCh = make(chan struct{})
	s.running = true

	stopCh := s.stopCh
	perConnWorkers := max(dnsWorkers/max(len(udpConns), 1), 4)
	for _, uc := range udpConns {
		conn := uc
		for range perConnWorkers {
			s.wg.Go(func() { s.udpLoop(conn, stopCh) })
		}
	}
	for _, tl := range tcpLns {
		ln := tl
		s.wg.Go(func() { s.tcpLoop(ln, stopCh) })
	}
	return nil
}

// Stop shuts down all UDP/TCP listeners cleanly.
func (s *DNSServer) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopCh)
	for _, c := range s.udpConns {
		_ = c.Close()
	}
	for _, l := range s.tcpLns {
		_ = l.Close()
	}
	s.udpConns = nil
	s.tcpLns = nil
	s.mu.Unlock()
	s.wg.Wait()
}

// resolveClientDNSListenAddrs resolves `127.0.0.1:<port>` plus local IPv4 addresses of clientIfaces
// so embedded Go DNS never binds wildcard *:5353 on WAN interfaces (P1-3).
func resolveClientDNSListenAddrs(clientIfaces []string, dnsPort int) []string {
	portStr := strconv.Itoa(dnsPort)
	seen := map[string]bool{"127.0.0.1": true}
	for _, name := range clientIfaces {
		iface, err := net.InterfaceByName(strings.TrimSpace(name))
		if err != nil {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			if parsed, ok := netip.AddrFromSlice(ip); ok {
				parsed = parsed.Unmap()
				if parsed.Is4() && !parsed.IsUnspecified() {
					seen[parsed.String()] = true
				}
			}
		}
	}
	ips := make([]string, 0, len(seen))
	for ip := range seen {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = net.JoinHostPort(ip, portStr)
	}
	return out
}

func normalizeListenAddrs(addrs []string) []string {
	seen := make(map[string]bool, len(addrs))
	out := make([]string, 0, len(addrs))
	for _, raw := range addrs {
		a := strings.TrimSpace(raw)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	if len(out) == 0 {
		out = []string{defaultDNSListenAddr}
	}
	return out
}
