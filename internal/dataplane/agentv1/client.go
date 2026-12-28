// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package agentv1

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const maxResponseBytes = 4 * 1024 * 1024 // 4 MiB safety cap

// ErrNotModified indicates HTTP 304 from GET /agent/v1/desired-state.
var ErrNotModified = errors.New("desired state not modified")

// ClientConfig configures the pull-only /agent/v1 transport client.
// Endpoint may be an HTTP(S) URL or "unix:///run/nezia/agent.sock" for privilege-separated local mode.
type ClientConfig struct {
	Endpoint   string
	NodeToken  string
	CACertPath string
	CertPath   string
	KeyPath    string
	Timeout    time.Duration
}

// Client speaks the /agent/v1 HTTP/JSON protocol over Unix socket, loopback, or TLS 1.3 mTLS.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient constructs a hardened /agent/v1 client.
func NewClient(cfg *ClientConfig) (*Client, error) {
	if cfg == nil || strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("agent client requires endpoint")
	}
	if strings.TrimSpace(cfg.NodeToken) == "" {
		return nil, errors.New("agent client requires node token")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	tr := &http.Transport{
		DisableKeepAlives:     false,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: timeout,
	}

	endpoint := strings.TrimSpace(cfg.Endpoint)
	baseURL := strings.TrimRight(endpoint, "/")
	if after, ok := strings.CutPrefix(endpoint, "unix://"); ok {
		sockPath := after
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		}
		baseURL = "http://nezia-local"
	} else if cfg.CACertPath != "" || cfg.CertPath != "" || cfg.KeyPath != "" {
		tlsCfg, err := buildTLSConfig(cfg.CACertPath, cfg.CertPath, cfg.KeyPath)
		if err != nil {
			return nil, err
		}
		tr.TLSClientConfig = tlsCfg
	} else {
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	}

	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(cfg.NodeToken),
		http: &http.Client{
			Transport:     tr,
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Register enrols/announces the agent and sends any adopt-v1 instances.
func (c *Client) Register(ctx context.Context, req *RegisterRequest) (*RegisterResponse, error) {
	var resp RegisterResponse
	if err := c.postJSON(ctx, "/agent/v1/register", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// FetchDesiredState pulls the latest desired state using optional ETag caching.
func (c *Client) FetchDesiredState(ctx context.Context, etag string) (*DesiredState, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/agent/v1/desired-state", http.NoBody)
	if err != nil {
		return nil, "", fmt.Errorf("build desired-state request: %w", err)
	}
	httpReq.Header.Set("X-Node-Token", c.token)
	httpReq.Header.Set("Accept", "application/json")
	if etag != "" {
		httpReq.Header.Set("If-None-Match", etag)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, "", fmt.Errorf("fetch desired-state: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, ErrNotModified
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, "", fmt.Errorf("read desired-state body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("desired-state HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var state DesiredState
	if err := json.Unmarshal(body, &state); err != nil {
		return nil, "", fmt.Errorf("decode desired-state: %w", err)
	}
	return &state, resp.Header.Get("ETag"), nil
}

// PostReport submits reconcile outcome, traffic, relay stats, and security audit to the MP.
func (c *Client) PostReport(ctx context.Context, rep *Report) error {
	return c.postJSON(ctx, "/agent/v1/report", rep, nil)
}

func (c *Client) postJSON(ctx context.Context, path string, payload, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s payload: %w", path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("build %s request: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Node-Token", c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("read %s response: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil && len(body) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode %s response: %w", path, err)
		}
	}
	return nil
}

func buildTLSConfig(caPath, certPath, keyPath string) (*tls.Config, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if caPath != "" {
		caPEM, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("read ca cert %s: %w", caPath, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, fmt.Errorf("invalid PEM in ca cert %s", caPath)
		}
		tlsCfg.RootCAs = pool
	}
	if (certPath != "") != (keyPath != "") {
		return nil, errors.New("both client mTLS cert and key paths must be set together")
	}
	if certPath != "" && keyPath != "" {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, fmt.Errorf("load client mTLS keypair: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	return tlsCfg, nil
}
