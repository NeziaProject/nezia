// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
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
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.ResponseHeaderTimeout = 30 * time.Second
		client = &http.Client{Timeout: 5 * time.Minute, Transport: tr}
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

func extractOTABinary(archive []byte, binName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("open gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binName && !strings.Contains(hdr.Name, "..") {
			return io.ReadAll(io.LimitReader(tr, maxOTABytes))
		}
	}
	return nil, fmt.Errorf("binary %q not found inside archive", binName)
}

func atomicReplaceAgent(ctx context.Context, target string, binBytes []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".nezia-agent-ota-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, wErr := tmp.Write(binBytes); wErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return wErr
	}
	_ = tmp.Chmod(0o755)
	_ = tmp.Close()

	if out, chkErr := exec.CommandContext(ctx, tmpPath, "version").CombinedOutput(); chkErr != nil { //nolint:gosec // verified SHA-256 OTA binary
		_ = os.Remove(tmpPath)
		return fmt.Errorf("self-check failed: %w (%s)", chkErr, strings.TrimSpace(string(out)))
	}

	bakPath := target + ".bak"
	hadOld := false
	if _, statErr := os.Stat(target); statErr == nil {
		if rErr := os.Rename(target, bakPath); rErr != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("backup existing binary: %w", rErr)
		}
		hadOld = true
	}
	if err := os.Rename(tmpPath, target); err != nil {
		if hadOld {
			_ = os.Rename(bakPath, target)
		}
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace binary: %w", err)
	}
	_ = os.Remove(bakPath)
	return nil
}
