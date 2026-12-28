// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	dohContentType         = "application/dns-message"
	upstreamDialTO         = 2 * time.Second
	upstreamReqTO          = 3 * time.Second
	maxDNSRespSize         = 4096
	upstreamPrimaryRetryIn = 5 * time.Minute
)

// UpstreamExchanger sends a wire-format DNS query to an upstream resolver.
type UpstreamExchanger interface {
	Exchange(ctx context.Context, query []byte, txID uint16) (resp []byte, label string, err error)
}

// UpstreamPool speaks RFC 8484 DoH (https://), RFC 7858 DoT (tls://), and UDP (ip:53)
// with optional Linux SO_MARK pinning so VPN-domain queries exit strictly through table 100.
type UpstreamPool struct {
	mu          sync.RWMutex
	endpoints   []string
	preferred   int
	preferredAt time.Time
	soMark      int
	httpCli     *http.Client
	dialer      *net.Dialer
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
	p.preferredAt = time.Time{}
	p.mu.Unlock()
}

// Exchange relays a DNS query across endpoints with automatic failover on transport errors
// and SERVFAIL/REFUSED responses (H-14), periodically returning to the primary DoH endpoint (M-22).
func (p *UpstreamPool) Exchange(ctx context.Context, query []byte, txID uint16) (resp []byte, label string, err error) {
	p.mu.RLock()
	eps := p.endpoints
	start := p.preferred
	prefAt := p.preferredAt
	cli := p.httpCli
	dialer := p.dialer
	p.mu.RUnlock()

	if len(eps) == 0 {
		return nil, "", errors.New("dns upstream pool is empty")
	}
	if start < 0 || start >= len(eps) || (start > 0 && time.Since(prefAt) >= upstreamPrimaryRetryIn) {
		start = 0
	}
	var (
		lastErr       error
		fallbackResp  []byte
		fallbackLabel string
	)
	for i := range eps {
		idx := (start + i) % len(eps)
		ep := eps[idx]
		out, exErr := exchangeSingle(ctx, cli, dialer, ep, query, txID)
		if exErr != nil {
			lastErr = fmt.Errorf("%s: %w", ep, exErr)
			continue
		}
		if isUpstreamServerFailure(out) {
			if fallbackResp == nil {
				fallbackResp, fallbackLabel = out, ep
			}
			lastErr = fmt.Errorf("%s: upstream rcode failure", ep)
			continue
		}
		p.mu.Lock()
		if idx < len(p.endpoints) && (p.preferred != idx || (idx > 0 && start == 0)) {
			p.preferred = idx
			p.preferredAt = time.Now()
		}
		p.mu.Unlock()
		return out, ep, nil
	}
	if fallbackResp != nil {
		return fallbackResp, fallbackLabel, nil
	}
	return nil, "", fmt.Errorf("all dns upstreams failed: %w", lastErr)
}

func isUpstreamServerFailure(wire []byte) bool {
	if len(wire) < 12 {
		return true
	}
	rcode := binary.BigEndian.Uint16(wire[2:4]) & 0x000F
	return rcode == 2 || rcode == 5 // SERVFAIL or REFUSED
}
