// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/dataplane/smartentry"
)

func TestCompileSmartEntryForProbeIncludesCatalogLists(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	// Seed offline disk cache for built-in catalog item "amnis-youtube" (tested via legacy alias "youtube").
	if err := os.WriteFile(filepath.Join(cacheDir, "amnis-youtube.txt"), []byte("youtube.com\ngooglevideo.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		probeCache: &probeULMCache{
			entries: make(map[string]probeCacheEntry),
			fetcher: &smartentry.Fetcher{
				CacheDir: cacheDir,
				// Force immediate disk-cache fallback without network I/O.
				Client: &http.Client{Transport: roundTripErr{}},
			},
		},
	}

	pol := &fleet.SmartEntryPolicy{
		Enabled:      true,
		EnabledLists: []string{"youtube"},
		CustomBypass: []string{"bypass.youtube.com"},
	}
	comp, err := s.compileSmartEntryForProbe(context.Background(), pol)
	if err != nil {
		t.Fatalf("compileSmartEntryForProbe: %v", err)
	}
	if rid, src, ok := comp.Engine.MatchWithSource("m.youtube.com"); !ok || rid != 1 || src != "amnis-youtube" {
		t.Fatalf("expected m.youtube.com -> vpn/amnis-youtube, got ok=%v rid=%d src=%q", ok, rid, src)
	}
	if rid, src, ok := comp.Engine.MatchWithSource("bypass.youtube.com"); !ok || rid != 0 {
		t.Fatalf("expected custom bypass to override catalog, got ok=%v rid=%d src=%q", ok, rid, src)
	}
}

type roundTripErr struct{}

func (roundTripErr) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, context.DeadlineExceeded
}
