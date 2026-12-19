// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package transit

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func TestParseAndValidateULMManifestAndSHA256(t *testing.T) {
	t.Parallel()

	sampleBody := []byte("example.com\napi.example.com\n")
	sum := sha256.Sum256(sampleBody)
	goodHex := hex.EncodeToString(sum[:])

	goodManifest := []byte(`{
		"version": "2026.12.19",
		"generated_at": "2026-12-19T00:00:00Z",
		"lists": {
			"amnis-ai-dev": {"path": "builtin/ai/amnis-ai-dev.list", "sha256": "` + goodHex + `", "entries": 2}
		}
	}`)
	m, err := ParseAndValidateULMManifest(goodManifest)
	if err != nil {
		t.Fatalf("ParseAndValidateULMManifest valid: %v", err)
	}
	if m.Version != "2026.12.19" || m.Lists["amnis-ai-dev"].Entries != 2 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if err := VerifyULMListBytes(sampleBody, goodHex); err != nil {
		t.Fatalf("VerifyULMListBytes expected pass: %v", err)
	}
	if err := VerifyULMListBytes([]byte("tampered"), goodHex); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on tampered body, got %v", err)
	}

	badCases := []struct {
		name string
		raw  string
	}{
		{"empty_lists", `{"version":"1","lists":{}}`},
		{"path_traversal", `{"version":"1","lists":{"amnis-ai-dev":{"path":"../../etc/passwd","sha256":"` + goodHex + `"}}}`},
		{"absolute_path", `{"version":"1","lists":{"amnis-ai-dev":{"path":"/etc/passwd","sha256":"` + goodHex + `"}}}`},
		{"bad_sha", `{"version":"1","lists":{"amnis-ai-dev":{"path":"a.list","sha256":"not-hex"}}}`},
		{"bad_id", `{"version":"1","lists":{"bad;rm -rf /":{"path":"a.list","sha256":"` + goodHex + `"}}}`},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseAndValidateULMManifest([]byte(tc.raw)); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("case %s: expected ErrInvalidInput, got %v", tc.name, err)
			}
		})
	}
}

func TestRenderSmartEntryULMScriptValidation(t *testing.T) {
	t.Parallel()

	script, err := RenderSmartEntryULMScript(&SmartEntryConfig{
		ExitHost: "198.51.100.10",
		ExitPort: 5559,
		ListIDs:  []string{"amnis-ai-dev", "amnis-youtube"},
	})
	if err != nil {
		t.Fatalf("RenderSmartEntryULMScript: %v", err)
	}
	for _, want := range []string{
		"198.51.100.10:5559",
		AmnisULMFeedBaseURL,
		"amnis-ai-dev amnis-youtube",
		"sha256sum -c",
		"nezia-ulm-sync.timer",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q", want)
		}
	}

	if _, err := RenderSmartEntryULMScript(&SmartEntryConfig{
		ExitHost:    "198.51.100.10",
		ExitPort:    5559,
		FeedBaseURL: "http://insecure.example.com",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected HTTPS validation error, got %v", err)
	}
	if _, err := RenderSmartEntryULMScript(&SmartEntryConfig{
		ExitHost: "198.51.100.10",
		ExitPort: 5559,
		ListIDs:  []string{"valid", "$(whoami)"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected list id shell-injection guard, got %v", err)
	}
}
