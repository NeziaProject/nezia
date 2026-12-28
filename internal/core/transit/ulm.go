// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package transit

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// AmnisULMFeedBaseURL is the base URL serving manifest.json and SHA-256 verified list files.
const AmnisULMFeedBaseURL = "https://amnisproject.github.io/amnis/lists"

// DefaultULMListIDs are the curated Amnis ULM 2.0 lists recommended for Smart Entry RU-split nodes.
var DefaultULMListIDs = []string{
	"amnis-ai-dev",
	"amnis-dev-tools",
	"amnis-youtube",
	"amnis-telegram",
}

var (
	reULMListID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	reSHA256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reSafeFeed  = regexp.MustCompile(`^https://[a-zA-Z0-9._:/-]+$`)
)

// ULMListEntry mirrors Amnis catalog.FeedListEntry inside manifest.json.
type ULMListEntry struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

// ULMManifest mirrors Amnis catalog.FeedManifest (SHA-256 verified OTA catalog).
type ULMManifest struct {
	Version     string                  `json:"version"`
	GeneratedAt string                  `json:"generated_at"`
	Lists       map[string]ULMListEntry `json:"lists"`
}

// SmartEntryConfig parameterizes the Mode B Smart Entry + Amnis ULM 2.0 sync script.
type SmartEntryConfig struct {
	ExitHost    string
	ExitPort    int
	FeedBaseURL string
	ListIDs     []string
}

// ParseAndValidateULMManifest decodes manifest.json and enforces fail-closed path & SHA-256 checks.
func ParseAndValidateULMManifest(raw []byte) (*ULMManifest, error) {
	var m ULMManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: parse ULM manifest: %w", domain.ErrInvalidInput, err)
	}
	if len(m.Lists) == 0 {
		return nil, fmt.Errorf("%w: ULM manifest contains no lists", domain.ErrInvalidInput)
	}
	for id, entry := range m.Lists {
		if !reULMListID.MatchString(id) {
			return nil, fmt.Errorf("%w: invalid ULM list id %q", domain.ErrInvalidInput, id)
		}
		if !isSafeRelativeFeedPath(entry.Path) {
			return nil, fmt.Errorf("%w: unsafe ULM manifest path %q for %s", domain.ErrInvalidInput, entry.Path, id)
		}
		if !reSHA256Hex.MatchString(strings.ToLower(strings.TrimSpace(entry.SHA256))) {
			return nil, fmt.Errorf("%w: invalid SHA-256 checksum for %s", domain.ErrInvalidInput, id)
		}
	}
	return &m, nil
}

// VerifyULMListBytes validates raw list bytes against the manifest's expected SHA-256 hex digest.
func VerifyULMListBytes(raw []byte, expectedSHA256 string) error {
	want := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !reSHA256Hex.MatchString(want) {
		return fmt.Errorf("%w: malformed expected sha256", domain.ErrInvalidInput)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return fmt.Errorf("%w: ULM list sha256 mismatch", domain.ErrInvalidInput)
	}
	return nil
}

// RenderSmartEntryULMScript produces an idempotent Mode B Smart Entry ULM 2.0 OTA sync script.
func RenderSmartEntryULMScript(cfg *SmartEntryConfig) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("%w: smart entry config is required", domain.ErrInvalidInput)
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(cfg.ExitHost))
	if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
		return "", fmt.Errorf("%w: exit host must be a routable IPv4", domain.ErrInvalidInput)
	}
	if cfg.ExitPort < 1 || cfg.ExitPort > 65535 {
		return "", fmt.Errorf("%w: invalid exit port", domain.ErrInvalidInput)
	}
	feedBase := strings.TrimRight(strings.TrimSpace(cfg.FeedBaseURL), "/")
	if feedBase == "" {
		feedBase = AmnisULMFeedBaseURL
	}
	parsedURL, err := url.Parse(feedBase)
	if err != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" || !reSafeFeed.MatchString(feedBase) {
		return "", fmt.Errorf("%w: feed base URL must be valid HTTPS without shell metacharacters", domain.ErrInvalidInput)
	}

	lists := cfg.ListIDs
	if len(lists) == 0 {
		lists = DefaultULMListIDs
	}
	cleanLists := make([]string, 0, len(lists))
	for _, rawID := range lists {
		id := strings.TrimSpace(rawID)
		if !reULMListID.MatchString(id) {
			return "", fmt.Errorf("%w: invalid list id %q", domain.ErrInvalidInput, rawID)
		}
		cleanLists = append(cleanLists, id)
	}
	listsJoined := strings.Join(cleanLists, " ")

	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
# Nezia 2.0 Mode B Smart Entry — Amnis ULM 2.0 OTA Feed Sync (ADR-0010/0011)
# Backbone Exit target: %s:%d
FEED_BASE='%s'
LIST_IDS='%s'
OUT_DIR='/etc/nezia/ulm-lists'

if [ "${1:-}" = "--uninstall" ]; then
  systemctl disable --now nezia-ulm-sync.timer 2>/dev/null || true
  rm -f /etc/systemd/system/nezia-ulm-sync.service /etc/systemd/system/nezia-ulm-sync.timer /usr/local/sbin/nezia-ulm-sync.sh
  systemctl daemon-reload 2>/dev/null || true
  echo "Nezia Smart Entry ULM 2.0 sync uninstalled."
  exit 0
fi

mkdir -p "${OUT_DIR}"
cat <<'SYNC' > /usr/local/sbin/nezia-ulm-sync.sh
#!/usr/bin/env bash
set -euo pipefail
FEED_BASE="%s"
LIST_IDS="%s"
OUT_DIR="/etc/nezia/ulm-lists"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

curl -fsSL --proto '=https' --tlsv1.2 --max-time 20 "${FEED_BASE}/manifest.json" -o "${TMP_DIR}/manifest.json"
for id in ${LIST_IDS}; do
  rel_path="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1]))["lists"].get(sys.argv[2],{}); print(d.get("path",""))' "${TMP_DIR}/manifest.json" "${id}")"
  want_sha="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1]))["lists"].get(sys.argv[2],{}); print(d.get("sha256",""))' "${TMP_DIR}/manifest.json" "${id}")"
  if [ -z "${rel_path}" ] || [ -z "${want_sha}" ] || [[ "${rel_path}" == *".."* ]] || [[ "${rel_path}" == /* ]] || [[ ! "${want_sha}" =~ ^[0-9a-fA-F]{64}$ ]]; then
    echo "ULM manifest validation failed for ${id}" >&2
    exit 1
  fi
  curl -fsSL --proto '=https' --tlsv1.2 --max-time 20 "${FEED_BASE}/${rel_path}" -o "${TMP_DIR}/${id}.list"
  echo "${want_sha}  ${TMP_DIR}/${id}.list" | sha256sum -c --quiet -
  install -m 0644 "${TMP_DIR}/${id}.list" "${OUT_DIR}/${id}.list"
done
systemctl reload smartdns 2>/dev/null || true
echo "Synced Amnis ULM 2.0 lists (${LIST_IDS}) into ${OUT_DIR}"
SYNC
chmod 0755 /usr/local/sbin/nezia-ulm-sync.sh

cat <<'UNIT' > /etc/systemd/system/nezia-ulm-sync.service
[Unit]
Description=Nezia Smart Entry — Amnis ULM 2.0 OTA List Sync
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/nezia-ulm-sync.sh
UNIT

cat <<'TIMER' > /etc/systemd/system/nezia-ulm-sync.timer
[Unit]
Description=Daily Amnis ULM 2.0 OTA List Sync

[Timer]
OnCalendar=daily
RandomizedDelaySec=1800
Persistent=true

[Install]
WantedBy=timers.target
TIMER

systemctl daemon-reload
systemctl enable --now nezia-ulm-sync.timer
/usr/local/sbin/nezia-ulm-sync.sh
`, addr.String(), cfg.ExitPort, feedBase, listsJoined, feedBase, listsJoined), nil
}

func isSafeRelativeFeedPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.ContainsAny(p, "\r\n\x00") {
		return false
	}
	clean := path.Clean(p)
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, "../") && !strings.HasPrefix(clean, "/")
}
