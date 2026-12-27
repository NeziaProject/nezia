// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/NeziaProject/nezia/internal/core/ulm"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	defaultULMCacheDir = "/var/lib/nezia-agent/ulm-cache"
	maxListBytes       = 10 * 1024 * 1024 // 10 MiB safety cap
	listFetchTimeout   = 25 * time.Second
)

var reSafeCacheID = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// Fetcher downloads ULM lists over HTTPS with anti-SSRF dial filtering, ETag caching,
// and persistent offline disk fallback when upstream mirrors are temporarily unreachable.
type Fetcher struct {
	CacheDir string
	Client   *http.Client
}

// NewFetcher constructs a hardened HTTPS list fetcher.
// Set soMark > 0 to route list downloads through table 100 (optional) or 0 for default host routing.
func NewFetcher(cacheDir string, soMark int) *Fetcher {
	if strings.TrimSpace(cacheDir) == "" {
		cacheDir = defaultULMCacheDir
	}
	return &Fetcher{
		CacheDir: cacheDir,
		Client:   NewSafeHTTPClient(soMark),
	}
}

// NewSafeHTTPClient builds an anti-SSRF HTTPS client that blocks loopback/RFC1918/link-local
// target IPs AFTER DNS resolution (prevents DNS rebinding SSRF).
func NewSafeHTTPClient(soMark int) *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	dialer.Control = func(_, address string, c syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		addr, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
			return fmt.Errorf("ssrf blocked: refusing connection to non-public IP %s", addr.String())
		}
		if soMark > 0 {
			var sockErr error
			if cErr := c.Control(func(fd uintptr) {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, soMark)
			}); cErr != nil {
				return cErr
			}
			return sockErr
		}
		return nil
	}
	return &http.Client{
		Timeout: listFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if _, err := ulm.ValidateExternalURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dialer.DialContext,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        8,
			IdleConnTimeout:     60 * time.Second,
			TLSHandshakeTimeout: 8 * time.Second,
		},
	}
}

// Fetch retrieves rawURL with ETag revalidation and falls back to disk cache on transient network errors.
func (f *Fetcher) Fetch(ctx context.Context, listID, rawURL string) (body string, fromCache bool, err error) {
	normURL, vErr := ulm.ValidateExternalURL(rawURL)
	if vErr != nil {
		return "", false, vErr
	}
	safeID := reSafeCacheID.ReplaceAllString(listID, "_")
	if safeID == "" {
		safeID = "list"
	}
	dataPath := filepath.Join(f.CacheDir, safeID+".txt")
	etagPath := filepath.Join(f.CacheDir, safeID+".etag")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normURL, http.NoBody)
	if err != nil {
		return f.fallbackCache(dataPath, err)
	}
	req.Header.Set("User-Agent", "Nezia-SmartEntry/2.0")
	if etag, rErr := os.ReadFile(etagPath); rErr == nil && strings.TrimSpace(string(etag)) != "" { //nolint:gosec // sanitized safeID inside fixed CacheDir
		req.Header.Set("If-None-Match", strings.TrimSpace(string(etag)))
	}

	cli := f.Client
	if cli == nil {
		cli = NewSafeHTTPClient(0)
	}
	res, err := cli.Do(req)
	if err != nil {
		return f.fallbackCache(dataPath, err)
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode == http.StatusNotModified {
		cached, cErr := os.ReadFile(dataPath) //nolint:gosec // sanitized safeID inside fixed CacheDir
		if cErr == nil {
			return string(cached), true, nil
		}
		return "", false, fmt.Errorf("304 not modified but local cache missing: %w", cErr)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return f.fallbackCache(dataPath, fmt.Errorf("http status %d", res.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxListBytes+1))
	if err != nil {
		return f.fallbackCache(dataPath, err)
	}
	if len(raw) > maxListBytes {
		return "", false, fmt.Errorf("list %s exceeds %d byte safety cap", listID, maxListBytes)
	}

	if mkErr := os.MkdirAll(f.CacheDir, 0o750); mkErr == nil {
		_ = os.WriteFile(dataPath, raw, 0o640)
		if etag := strings.TrimSpace(res.Header.Get("ETag")); etag != "" {
			_ = os.WriteFile(etagPath, []byte(etag), 0o640)
		}
	}
	return string(raw), false, nil
}

func (f *Fetcher) fallbackCache(dataPath string, fetchErr error) (body string, fromCache bool, err error) {
	if cached, err := os.ReadFile(dataPath); err == nil && len(cached) > 0 { //nolint:gosec // sanitized safeID inside fixed CacheDir
		return string(cached), true, nil
	}
	return "", false, fetchErr
}

// FetchPolicySources downloads all enabled builtin catalog and user external lists in pol.
func (f *Fetcher) FetchPolicySources(ctx context.Context, pol *agentv1.SmartEntryPolicy) (sources []ulm.ListSource, errs []string) {
	for _, id := range pol.EnabledLists {
		item, ok := ulm.LookupCatalogItem(id)
		if !ok {
			continue
		}
		body, _, err := f.Fetch(ctx, item.ID, item.URL)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", item.ID, err))
			continue
		}
		sources = append(sources, ulm.ListSource{ID: item.ID, RouteID: item.RouteID, Content: body})
	}
	for _, ext := range pol.ExternalLists {
		if !ext.Enabled || strings.TrimSpace(ext.URL) == "" {
			continue
		}
		body, _, err := f.Fetch(ctx, "ext-"+ext.ID, ext.URL)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", ext.Name, err))
			continue
		}
		sources = append(sources, ulm.ListSource{ID: "ext-" + ext.ID, RouteID: ulm.RouteID(ext.RouteID), Content: body})
	}
	return sources, errs
}
