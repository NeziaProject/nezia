// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// ClientContext stores remote Control Plane connection parameters for the thin CLI & MCP server.
type ClientContext struct {
	URL         string `yaml:"url" json:"url"`
	Token       string `yaml:"token" json:"token"`
	CAFile      string `yaml:"ca_file,omitempty" json:"ca_file,omitempty"`
	InsecureVPN bool   `yaml:"insecure_vpn,omitempty" json:"insecure_vpn,omitempty"`
	UpdatedAt   string `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
}

func isHelpArg(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

// APIClient calls the Nezia Control Plane REST API (/api/v1/*) over HTTPS or local loopback.
type APIClient struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// DefaultContextPath returns ~/.config/nezia/context.yaml (or $NEZIA_CONTEXT_PATH).
// Never falls back to world-readable /tmp to avoid exposing tokens on shared hosts (H-29).
func DefaultContextPath() string {
	if p := strings.TrimSpace(os.Getenv("NEZIA_CONTEXT_PATH")); p != "" {
		return p
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "nezia", "context.yaml")
	}
	return ""
}

// LoadCLIContext reads a saved context.yaml file if present.
func LoadCLIContext(path string) (*ClientContext, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultContextPath()
	}
	if strings.TrimSpace(path) == "" {
		return nil, os.ErrNotExist
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator CLI config path
	if err != nil {
		return nil, err
	}
	var ctx ClientContext
	if err := yaml.Unmarshal(raw, &ctx); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	ctx.URL = strings.TrimRight(strings.TrimSpace(ctx.URL), "/")
	ctx.Token = strings.TrimSpace(ctx.Token)
	return &ctx, nil
}

// SaveCLIContext writes context.yaml atomically with 0600 permissions.
func SaveCLIContext(path string, c *ClientContext) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultContextPath()
	}
	if strings.TrimSpace(path) == "" {
		return errors.New("cannot determine CLI config path: set HOME or NEZIA_CONTEXT_PATH")
	}
	cp := *c
	cp.URL = strings.TrimRight(strings.TrimSpace(cp.URL), "/")
	cp.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	raw, err := yaml.Marshal(&cp)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, string(raw), 0o600)
}

// ResolveAPIClient constructs an APIClient using explicit overrides, env vars,
// saved ~/.config/nezia/context.yaml, or local /etc/nezia/serve.env fallback.
func ResolveAPIClient(urlOverride, tokenOverride, contextPath string) (*APIClient, *ClientContext, error) {
	resolved := &ClientContext{}
	if saved, err := LoadCLIContext(contextPath); err == nil {
		*resolved = *saved
	}
	if envURL := strings.TrimSpace(os.Getenv("NEZIA_API_URL")); envURL != "" {
		resolved.URL = envURL
	}
	if envTok := strings.TrimSpace(os.Getenv("NEZIA_API_TOKEN")); envTok != "" {
		resolved.Token = envTok
	} else if envTok := strings.TrimSpace(os.Getenv("NEZIA_SERVICE_TOKEN")); envTok != "" && resolved.Token == "" {
		resolved.Token = envTok
	}
	if strings.TrimSpace(urlOverride) != "" {
		resolved.URL = strings.TrimSpace(urlOverride)
	}
	if strings.TrimSpace(tokenOverride) != "" {
		resolved.Token = strings.TrimSpace(tokenOverride)
	}
	// Local Control Plane fallback: read /etc/nezia/serve.env ONLY when targeting loopback
	// so the host's local NEZIA_SERVICE_TOKEN is never sent to an external URL (H-29).
	if resolved.URL == "" || resolved.Token == "" {
		vals, _ := readKeyValFile(defaultServeEnvPath)
		if resolved.URL == "" {
			if lb := strings.TrimSpace(vals["NEZIA_LOOPBACK_ADDR"]); lb != "" {
				resolved.URL = "http://" + lb
			}
		}
		if resolved.Token == "" && isLoopbackAPIURL(resolved.URL) {
			resolved.Token = strings.TrimSpace(vals["NEZIA_SERVICE_TOKEN"])
		}
	}
	if resolved.URL == "" {
		return nil, nil, errors.New("no Nezia Control Plane configured — run `nezia login <url> --token <token>` or set NEZIA_API_URL")
	}
	if resolved.Token == "" {
		return nil, nil, errors.New("no API token configured — run `nezia login` or `nezia service-token ensure` on the Control Plane host")
	}
	client, err := NewAPIClient(resolved)
	if err != nil {
		return nil, nil, err
	}
	return client, resolved, nil
}

// NewAPIClient builds an HTTP client for the given ClientContext.
func NewAPIClient(c *ClientContext) (*APIClient, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(c.URL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid Control Plane URL %q (want http:// or https://)", c.URL)
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(c.CAFile) != "" {
		pemBytes, rErr := os.ReadFile(c.CAFile) //nolint:gosec // user-specified CA path
		if rErr != nil {
			return nil, fmt.Errorf("read ca_file %s: %w", c.CAFile, rErr)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("invalid PEM CA certificate in %s", c.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	if c.InsecureVPN {
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // explicit opt-in for self-signed VPN-gateway TLS (e.g. https://10.8.1.1)
	}
	return &APIClient{
		BaseURL: u.String(),
		Token:   strings.TrimSpace(c.Token),
		HTTP: &http.Client{
			Timeout:       30 * time.Second,
			Transport:     &http.Transport{TLSClientConfig: tlsCfg},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// DoJSON performs an authenticated JSON request against /api/v1/* and decodes the response into dst.
func (c *APIClient) DoJSON(ctx context.Context, method, apiPath string, reqBody, dst any) error {
	var body io.Reader = http.NoBody
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+apiPath, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("X-Service-Token", c.Token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var apiErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &apiErr) == nil && apiErr.Error != "" {
			return fmt.Errorf("HTTP %d: %s", res.StatusCode, apiErr.Error)
		}
		return fmt.Errorf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	if dst != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("decode response from %s: %w", apiPath, err)
		}
	}
	return nil
}

// ResolveNodeID finds a node ID by exact ID or case-insensitive name via /api/v1/nodes.
func (c *APIClient) ResolveNodeID(ctx context.Context, ref string) (id, name string, err error) {
	var res struct {
		Nodes []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"nodes"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, "/api/v1/nodes", nil, &res); err != nil {
		return "", "", err
	}
	clean := strings.TrimSpace(ref)
	for _, n := range res.Nodes {
		if n.ID == clean || strings.EqualFold(n.Name, clean) {
			return n.ID, n.Name, nil
		}
	}
	return "", "", fmt.Errorf("node %q not found", ref)
}
