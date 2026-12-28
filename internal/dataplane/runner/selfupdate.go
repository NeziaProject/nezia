// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

const (
	defaultOTARepo   = "NeziaProject/nezia"
	defaultOTADLBase = "https://github.com"
	maxOTABytes      = 80 << 20 // 80 MiB hard cap
	exitCodeRestart  = 75       // EX_TEMPFAIL triggers clean systemd restart via SuccessExitStatus+RestartForceExitStatus
)

var reSemVerTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[A-Za-z0-9.]+)?$`)

// SelfUpdateConfig configures fail-closed SHA-256 agent OTA upgrades.
type SelfUpdateConfig struct {
	Repo           string
	DownloadBase   string
	TargetPath     string
	BinaryName     string
	CurrentVersion string
	HTTPClient     *http.Client
}

// SelfUpdate downloads, SHA-256 verifies, self-checks, and atomically replaces the
// running agent executable when targetVersion is newer than CurrentVersion.
func SelfUpdate(ctx context.Context, targetVersion string, cfg *SelfUpdateConfig) (upgraded bool, detail string, err error) {
	tag := normalizeTag(targetVersion)
	if !reSemVerTag.MatchString(tag) {
		return false, "", fmt.Errorf("invalid target agent version %q", targetVersion)
	}
	var c SelfUpdateConfig
	if cfg != nil {
		c = *cfg
	}
	curVer := strings.TrimSpace(c.CurrentVersion)
	if curVer == "" {
		curVer = buildinfo.Version
	}
	if curVer != "" && curVer != "dev" && vpn.CompareSemVer(curVer, tag) >= 0 {
		return false, "", nil
	}

	targetPath := strings.TrimSpace(c.TargetPath)
	if targetPath == "" {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return false, "", fmt.Errorf("resolve executable: %w", exeErr)
		}
		if resolved, symErr := filepath.EvalSymlinks(exe); symErr == nil {
			exe = resolved
		}
		targetPath = exe
	}
	binName := strings.TrimSpace(c.BinaryName)
	if binName == "" {
		if filepath.Base(targetPath) == "nezia" {
			binName = "nezia"
		} else {
			binName = "nezia-agent"
		}
	}
	if binName != "nezia" && binName != "nezia-agent" {
		return false, "", fmt.Errorf("unsupported agent binary %q", binName)
	}

	repo := strings.TrimSpace(c.Repo)
	if repo == "" {
		repo = defaultOTARepo
	}
	dlBase := strings.TrimRight(strings.TrimSpace(c.DownloadBase), "/")
	if dlBase == "" {
		dlBase = defaultOTADLBase
	}
	client := c.HTTPClient
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.ResponseHeaderTimeout = 30 * time.Second
		baseHost := ""
		if u, uErr := url.Parse(dlBase); uErr == nil {
			baseHost = strings.ToLower(u.Hostname())
		}
		client = &http.Client{
			Timeout:       5 * time.Minute,
			Transport:     tr,
			CheckRedirect: otaRedirectPolicy(baseHost),
		}
	}

	ver := strings.TrimPrefix(tag, "v")
	assetName := fmt.Sprintf("%s_%s_%s_%s.tar.gz", binName, ver, runtime.GOOS, runtime.GOARCH)
	baseURL := fmt.Sprintf("%s/%s/releases/download/%s", dlBase, repo, tag)

	checksumRaw, err := fetchOTABytes(ctx, client, baseURL+"/checksums.txt", 2<<20)
	if err != nil {
		return false, "", fmt.Errorf("fetch checksums.txt: %w", err)
	}
	expectedHash, err := findOTAChecksum(checksumRaw, assetName)
	if err != nil {
		return false, "", err
	}
	archiveRaw, err := fetchOTABytes(ctx, client, baseURL+"/"+assetName, maxOTABytes)
	if err != nil {
		return false, "", fmt.Errorf("fetch %s: %w", assetName, err)
	}

	sum := sha256.Sum256(archiveRaw)
	gotHash := hex.EncodeToString(sum[:])
	if !auth.EqualConstantTime(strings.ToLower(expectedHash), gotHash) {
		return false, "", fmt.Errorf("sha256 mismatch for %s (aborted)", assetName)
	}

	binBytes, err := extractOTABinary(archiveRaw, binName)
	if err != nil {
		return false, "", err
	}
	if err := atomicReplaceAgent(ctx, targetPath, binBytes); err != nil {
		return false, "", err
	}
	cleanupLegacyAgentDuplicate(targetPath)
	ensureAgentUnitDropIn(ctx)
	return true, fmt.Sprintf("agent:%s->%s", binName, tag), nil
}

func normalizeTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	return s
}

func fetchOTABytes(ctx context.Context, c *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func findOTAChecksum(raw []byte, asset string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum entry for %s not found", asset)
}
