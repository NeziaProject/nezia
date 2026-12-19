// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
)

const (
	defaultReleaseAPIURL = "https://api.github.com/repos/NeziaProject/nezia/releases/latest"
	updateCacheTTL       = time.Hour
)

type cachedRelease struct {
	TagName     string
	HTMLURL     string
	PublishedAt string
	Notes       string
	Status      string // ok | unreachable
	CheckedAt   time.Time
}

type updateCache struct {
	mu      sync.Mutex
	apiURL  string
	client  *http.Client
	current *cachedRelease
}

func newUpdateCache() *updateCache {
	return &updateCache{
		apiURL: defaultReleaseAPIURL,
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

func (u *updateCache) get(ctx context.Context, force bool) cachedRelease {
	u.mu.Lock()
	if !force && u.current != nil && time.Since(u.current.CheckedAt) < updateCacheTTL {
		cp := *u.current
		u.mu.Unlock()
		return cp
	}
	apiURL := u.apiURL
	client := u.client
	u.mu.Unlock()

	res := fetchLatestRelease(ctx, client, apiURL)
	u.mu.Lock()
	u.current = &res
	u.mu.Unlock()
	return res
}

func fetchLatestRelease(ctx context.Context, client *http.Client, apiURL string) cachedRelease {
	now := time.Now().UTC()
	out := cachedRelease{Status: "unreachable", CheckedAt: now}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, http.NoBody)
	if err != nil {
		return out
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Nezia/"+buildinfo.Version)
	resp, err := client.Do(req)
	if err != nil {
		return out
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out
	}
	var body struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Body        string `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || strings.TrimSpace(body.TagName) == "" {
		return out
	}
	notes := strings.TrimSpace(body.Body)
	if len(notes) > 600 {
		notes = notes[:600] + "…"
	}
	return cachedRelease{
		TagName:     strings.TrimSpace(body.TagName),
		HTMLURL:     strings.TrimSpace(body.HTMLURL),
		PublishedAt: strings.TrimSpace(body.PublishedAt),
		Notes:       notes,
		Status:      "ok",
		CheckedAt:   now,
	}
}
