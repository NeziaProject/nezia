// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func (s *DNSServer) udpLoop(conn *net.UDPConn, stopCh <-chan struct{}) {
	buf := make([]byte, maxDNSRespSize)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-stopCh:
				return
			default:
				continue
			}
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		resp, hErr := s.HandleQuery(context.Background(), pkt)
		if hErr == nil && len(resp) > 0 {
			_, _ = conn.WriteToUDP(resp, addr)
		}
	}
}

const maxConcurrentTCPDNS = 64

func (s *DNSServer) tcpLoop(ln *net.TCPListener, stopCh <-chan struct{}) {
	sem := make(chan struct{}, maxConcurrentTCPDNS)
	for {
		conn, err := ln.AcceptTCP()
		if err != nil {
			select {
			case <-stopCh:
				return
			case <-time.After(50 * time.Millisecond):
				continue
			}
		}
		select {
		case sem <- struct{}{}:
			go func(c *net.TCPConn) {
				defer func() { <-sem }()
				s.handleTCPConn(c)
			}(conn)
		default:
			_ = conn.Close()
		}
	}
}

func (s *DNSServer) handleTCPConn(conn *net.TCPConn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return
	}
	n := int(binary.BigEndian.Uint16(lenBuf[:]))
	if n < 12 || n > maxDNSRespSize {
		return
	}
	q := make([]byte, n)
	if _, err := io.ReadFull(conn, q); err != nil {
		return
	}
	resp, err := s.handleQuery(context.Background(), q, "tcp")
	if err != nil || len(resp) == 0 || len(resp) > maxDNSRespSize {
		return
	}
	frame := make([]byte, 2+len(resp))
	binary.BigEndian.PutUint16(frame[:2], uint16(len(resp))) //nolint:gosec // bounded by maxDNSRespSize (4096)
	copy(frame[2:], resp)
	_, _ = conn.Write(frame)
}

func (s *DNSServer) recordEvent(domain, route, listName, source string, ips []string, took time.Duration) {
	ev := agentv1.DNSQueryEvent{
		Time:   time.Now().UTC().Format(time.RFC3339),
		Domain: domain,
		Route:  route,
		List:   listName,
		Source: source,
		IPs:    ips,
		TookMs: int(took.Milliseconds()),
	}
	s.mu.Lock()
	if len(s.recent) >= recentQueriesCap {
		copy(s.recent, s.recent[1:])
		s.recent[len(s.recent)-1] = ev
	} else {
		s.recent = append(s.recent, ev)
	}
	s.mu.Unlock()
}

func packEmptyNoError(hdr dnsmessage.Header, q *dnsmessage.Question) ([]byte, error) {
	var msg dnsmessage.Message
	msg.ID = hdr.ID
	msg.Response = true
	msg.RecursionDesired = hdr.RecursionDesired
	msg.RecursionAvailable = true
	msg.RCode = dnsmessage.RCodeSuccess
	msg.Questions = []dnsmessage.Question{*q}
	return msg.Pack()
}

func extractAAndTTL(raw []byte) ([]string, time.Duration) {
	var p dnsmessage.Parser
	if _, err := p.Start(raw); err != nil {
		return nil, minCacheTTL
	}
	_ = p.SkipAllQuestions()
	var ips []string
	var minTTL uint32
	for {
		hdr, err := p.AnswerHeader()
		if err != nil {
			break
		}
		if hdr.TTL > 0 && (minTTL == 0 || hdr.TTL < minTTL) {
			minTTL = hdr.TTL
		}
		if hdr.Type == dnsmessage.TypeA {
			if a, aErr := p.AResource(); aErr == nil {
				ips = append(ips, net.IP(a.A[:]).String())
			}
		} else {
			_ = p.SkipAnswer()
		}
	}
	ttl := max(time.Duration(minTTL)*time.Second, minCacheTTL)
	return ips, ttl
}
