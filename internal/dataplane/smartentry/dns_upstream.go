// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	dohContentType = "application/dns-message"
	upstreamDialTO = 2 * time.Second
	upstreamReqTO  = 3 * time.Second
	maxDNSRespSize = 4096
)

// UpstreamExchanger sends a wire-format DNS query to an upstream resolver.
type UpstreamExchanger interface {
	Exchange(ctx context.Context, query []byte, txID uint16) (resp []byte, label string, err error)
}

// UpstreamPool speaks RFC 8484 DoH (https://), RFC 7858 DoT (tls://), and UDP (ip:53)
// with optional Linux SO_MARK pinning so VPN-domain queries exit strictly through table 100.
type UpstreamPool struct {
	mu        sync.RWMutex
	endpoints []string
	preferred int
	soMark    int
	httpCli   *http.Client
	dialer    *net.Dialer
}

// NewUpstreamPool constructs an upstream resolver pool with optional SO_MARK (0 = direct WAN).
func NewUpstreamPool(endpoints []string, soMark int, customHTTP *http.Client) *UpstreamPool {
	dialer := &net.Dialer{
		Timeout:   upstreamDialTO,
		KeepAlive: 30 * time.Second,
	}
	if soMark > 0 {
		mark := soMark
		dialer.Control = func(_, _ string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, mark)
			}); err != nil {
				return err
			}
			return sockErr
		}
	}
	cli := customHTTP
	if cli == nil {
		cli = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				Proxy:                 nil,
				DialContext:           dialer.DialContext,
				TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          16,
				MaxIdleConnsPerHost:   4,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   upstreamDialTO,
				ExpectContinueTimeout: 500 * time.Millisecond,
			},
		}
	}
	p := &UpstreamPool{soMark: soMark, httpCli: cli, dialer: dialer}
	p.SetEndpoints(endpoints)
	return p
}

// SetEndpoints atomically replaces the upstream endpoint list.
func (p *UpstreamPool) SetEndpoints(endpoints []string) {
	clean := make([]string, 0, len(endpoints))
	for _, raw := range endpoints {
		if s := strings.TrimSpace(raw); s != "" {
			clean = append(clean, s)
		}
	}
	p.mu.Lock()
	p.endpoints = clean
	p.preferred = 0
	p.mu.Unlock()
}

// Exchange relays a DNS query across endpoints with sticky preference and automatic failover.
func (p *UpstreamPool) Exchange(ctx context.Context, query []byte, txID uint16) (resp []byte, label string, err error) {
	p.mu.RLock()
	eps := p.endpoints
	start := p.preferred
	cli := p.httpCli
	dialer := p.dialer
	p.mu.RUnlock()

	if len(eps) == 0 {
		return nil, "", errors.New("dns upstream pool is empty")
	}
	if start < 0 || start >= len(eps) {
		start = 0
	}
	var lastErr error
	for i := range eps {
		idx := (start + i) % len(eps)
		ep := eps[idx]
		out, err := exchangeSingle(ctx, cli, dialer, ep, query, txID)
		if err == nil {
			if idx != start {
				p.mu.Lock()
				if idx < len(p.endpoints) {
					p.preferred = idx
				}
				p.mu.Unlock()
			}
			return out, ep, nil
		}
		lastErr = fmt.Errorf("%s: %w", ep, err)
	}
	return nil, "", fmt.Errorf("all dns upstreams failed: %w", lastErr)
}

func exchangeSingle(ctx context.Context, cli *http.Client, dialer *net.Dialer, ep string, query []byte, txID uint16) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, upstreamReqTO)
	defer cancel()

	switch {
	case strings.HasPrefix(ep, "https://"):
		return exchangeDoH(reqCtx, cli, ep, query, txID)
	case strings.HasPrefix(ep, "tls://"):
		return exchangeDoT(reqCtx, dialer, strings.TrimPrefix(ep, "tls://"), query, txID)
	default:
		addr := strings.TrimPrefix(ep, "udp://")
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "53")
		}
		return exchangeUDP(reqCtx, dialer, addr, query, txID)
	}
}

func exchangeDoH(ctx context.Context, cli *http.Client, urlStr string, query []byte, txID uint16) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", dohContentType)
	req.Header.Set("Accept", dohContentType)
	res, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 256))
		return nil, fmt.Errorf("doh http %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxDNSRespSize+1))
	if err != nil {
		return nil, fmt.Errorf("read doh response: %w", err)
	}
	if len(body) < 12 || len(body) > maxDNSRespSize {
		return nil, fmt.Errorf("invalid doh response len=%d", len(body))
	}
	if binary.BigEndian.Uint16(body[:2]) != txID {
		return nil, errors.New("doh txID mismatch")
	}
	return body, nil
}

func exchangeDoT(ctx context.Context, dialer *net.Dialer, addr string, query []byte, txID uint16) ([]byte, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
		addr = net.JoinHostPort(addr, "853")
	}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(rawConn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	defer func() { _ = tlsConn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	}
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if len(query) > maxDNSRespSize {
		return nil, fmt.Errorf("dot query exceeds max size %d", maxDNSRespSize)
	}
	frame := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(frame[:2], uint16(len(query))) //nolint:gosec // bounded by maxDNSRespSize (4096)
	copy(frame[2:], query)
	if _, err := tlsConn.Write(frame); err != nil {
		return nil, err
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(tlsConn, lenBuf[:]); err != nil {
		return nil, err
	}
	respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if respLen < 12 || respLen > maxDNSRespSize {
		return nil, fmt.Errorf("invalid dot response len %d", respLen)
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(tlsConn, resp); err != nil {
		return nil, err
	}
	if binary.BigEndian.Uint16(resp[:2]) != txID {
		return nil, errors.New("dot txID mismatch")
	}
	return resp, nil
}

func exchangeUDP(ctx context.Context, dialer *net.Dialer, addr string, query []byte, txID uint16) ([]byte, error) {
	conn, err := dialer.DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, maxDNSRespSize)
	for range 3 {
		n, rErr := conn.Read(buf)
		if rErr != nil {
			return nil, rErr
		}
		if n >= 12 && binary.BigEndian.Uint16(buf[:2]) == txID {
			return buf[:n], nil
		}
	}
	return nil, errors.New("udp dns txID mismatch")
}
