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
)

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
