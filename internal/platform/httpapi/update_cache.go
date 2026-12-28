// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

var (
	reLeadingCommitHash = regexp.MustCompile(`^[0-9a-f]{7,40}\s+`)
	reMarkdownBold      = regexp.MustCompile(`\*\*([^*]+)\*\*`)
)

const (
	defaultReleaseAPIURL   = "https://api.github.com/repos/NeziaProject/nezia/releases/latest"
	updateCacheTTL         = time.Hour
	updateCacheErrorTTL    = time.Minute
	releaseNotifyInterval  = 6 * time.Hour
	lastNotifiedReleaseKey = "last_notified_release"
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
	if !force && u.current != nil {
		ttl := updateCacheTTL
		if u.current.Status != "ok" {
			ttl = updateCacheErrorTTL
		}
		if time.Since(u.current.CheckedAt) < ttl {
			cp := *u.current
			u.mu.Unlock()
			return cp
		}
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
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ReleaseCheck/1.0)")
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
	return cachedRelease{
		TagName:     strings.TrimSpace(body.TagName),
		HTMLURL:     strings.TrimSpace(body.HTMLURL),
		PublishedAt: strings.TrimSpace(body.PublishedAt),
		Notes:       sanitizeReleaseNotes(body.Body),
		Status:      "ok",
		CheckedAt:   now,
	}
}

func sanitizeReleaseNotes(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		low := strings.ToLower(s)
		if low == "## changelog" || low == "# changelog" || strings.HasPrefix(low, "full changelog:") {
			continue
		}
		if after, ok := strings.CutPrefix(s, "### "); ok {
			out = append(out, after+":")
			continue
		}
		if strings.HasPrefix(s, "## ") {
			continue
		}
		bullet := strings.HasPrefix(s, "* ") || strings.HasPrefix(s, "- ")
		if bullet {
			s = strings.TrimSpace(s[2:])
		}
		s = reLeadingCommitHash.ReplaceAllString(s, "")
		if strings.HasPrefix(strings.ToLower(s), "merge pull request #") {
			continue
		}
		s = reMarkdownBold.ReplaceAllString(s, "$1")
		if bullet {
			s = "• " + s
		}
		out = append(out, s)
	}
	res := strings.Join(out, "\n")
	runes := []rune(res)
	if len(runes) > 680 {
		res = strings.TrimSpace(string(runes[:680])) + "…"
	}
	return res
}

func (s *Server) runReleaseNotifier(ctx context.Context) {
	if s.updates == nil || s.bus == nil {
		return
	}
	s.checkAndNotifyRelease(ctx)
	ticker := time.NewTicker(releaseNotifyInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.checkAndNotifyRelease(ctx)
		}
	}
}

func (s *Server) checkAndNotifyRelease(ctx context.Context) {
	if st, err := s.store.GetSetting(ctx, "update_check_enabled"); err == nil && strings.TrimSpace(st.Value) == "false" {
		return
	}
	cur := strings.TrimSpace(buildinfo.Version)
	if cur == "" || cur == "dev" {
		return
	}
	rel := s.updates.get(ctx, false)
	if rel.Status != "ok" || rel.TagName == "" || vpn.CompareSemVer(cur, rel.TagName) >= 0 {
		return
	}
	if st, err := s.store.GetSetting(ctx, lastNotifiedReleaseKey); err == nil && strings.TrimSpace(st.Value) == rel.TagName {
		return
	}
	_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: lastNotifiedReleaseKey, Value: rel.TagName})
	msg := "New Nezia release " + rel.TagName + " available (running " + cur + ")"
	if rel.HTMLURL != "" {
		msg += "\n" + rel.HTMLURL
	}
	s.bus.Publish(&plugins.Event{
		Type:     "update.available",
		Severity: severityInfo,
		Message:  msg,
	})
}
