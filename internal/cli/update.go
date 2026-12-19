// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
)

const (
	defaultGitHubRepo = "NeziaProject/nezia"
	defaultAPIBase    = "https://api.github.com"
	defaultDLBase     = "https://github.com"
	maxArchiveBytes   = 80 << 20 // 80 MiB hard cap
)

// UpdateOptions configures fail-closed SHA-256 OTA self-upgrade with rollback.
type UpdateOptions struct {
	Repo         string
	Version      string // "latest" or "v2.x.y"
	BinaryName   string // "nezia" or "nezia-agent"
	TargetPath   string
	APIBase      string
	DownloadBase string
	HTTPClient   *http.Client
	DryRun       bool
	SkipRestart  bool
}

// RunUpdate executes `nezia update` from CLI arguments.
func RunUpdate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts UpdateOptions
	fs.StringVar(&opts.Repo, "repo", defaultGitHubRepo, "GitHub repository (owner/name)")
	fs.StringVar(&opts.Version, "version", "latest", "Target release tag (e.g. v2.0.0 or latest)")
	fs.StringVar(&opts.BinaryName, "binary", "nezia", "Binary to update (nezia|nezia-agent)")
	fs.StringVar(&opts.TargetPath, "target", "", "Target binary path (defaults to current executable)")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "Verify release & checksum without replacing binary")
	fs.BoolVar(&opts.SkipRestart, "no-restart", false, "Do not restart systemd units after upgrade")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := ExecuteUpdate(ctx, &opts, stdout); err != nil {
		NewPrinter(stderr).Err("update failed: %v", err)
		return 1
	}
	return 0
}

// ExecuteUpdate downloads, SHA-256 verifies, atomically installs, self-checks, or rolls back.
func ExecuteUpdate(ctx context.Context, opts *UpdateOptions, out io.Writer) error {
	p := NewPrinter(out)
	repo := defaultStr(opts.Repo, defaultGitHubRepo)
	binName := defaultStr(opts.BinaryName, "nezia")
	if binName != "nezia" && binName != "nezia-agent" {
		return fmt.Errorf("unsupported binary %q", binName)
	}
	apiBase := strings.TrimRight(defaultStr(opts.APIBase, defaultAPIBase), "/")
	dlBase := strings.TrimRight(defaultStr(opts.DownloadBase, defaultDLBase), "/")
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}

	target := strings.TrimSpace(opts.TargetPath)
	if target == "" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable path: %w", err)
		}
		target = exe
	}

	p.Banner("Fail-Closed SHA-256 OTA Update", fmt.Sprintf("%s · %s/%s", binName, runtime.GOOS, runtime.GOARCH))
	tag, err := resolveReleaseTag(ctx, client, apiBase, repo, defaultStr(opts.Version, "latest"))
	if err != nil {
		return err
	}
	ver := strings.TrimPrefix(tag, "v")
	assetName := fmt.Sprintf("%s_%s_%s_%s.tar.gz", binName, ver, runtime.GOOS, runtime.GOARCH)
	p.Step("Downloading %s and checksums.txt (%s)...", assetName, tag)

	checksumRaw, err := fetchBytes(ctx, client, fmt.Sprintf("%s/%s/releases/download/%s/checksums.txt", dlBase, repo, tag), 2<<20)
	if err != nil {
		return fmt.Errorf("fetch checksums.txt: %w", err)
	}
	expectedHash, err := findChecksum(checksumRaw, assetName)
	if err != nil {
		return err
	}
	archiveRaw, err := fetchBytes(ctx, client, fmt.Sprintf("%s/%s/releases/download/%s/%s", dlBase, repo, tag, assetName), maxArchiveBytes)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", assetName, err)
	}

	sum := sha256.Sum256(archiveRaw)
	gotHash := hex.EncodeToString(sum[:])
	if !auth.EqualConstantTime(strings.ToLower(expectedHash), gotHash) {
		return fmt.Errorf("sha256 mismatch for %s: expected %s, got %s (aborted)", assetName, expectedHash, gotHash)
	}
	p.OK("SHA-256 verified: %s", gotHash[:16]+"...")

	binBytes, err := extractBinaryFromTarGz(archiveRaw, binName)
	if err != nil {
		return err
	}
	if opts.DryRun {
		p.OK("Dry-run passed: verified %d-byte %s binary", len(binBytes), binName)
		return nil
	}

	if err := atomicReplaceWithRollback(ctx, target, binBytes); err != nil {
		return err
	}
	p.OK("Upgraded %s to %s (self-check passed)", target, tag)

	if !opts.SkipRestart && os.Geteuid() == 0 {
		_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia.service", "nezia-agent.service").Run()
	}
	return nil
}

func resolveReleaseTag(ctx context.Context, c *http.Client, apiBase, repo, ver string) (string, error) {
	u := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo)
	if ver != "latest" {
		u = fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiBase, repo, ver)
	}
	raw, err := fetchBytes(ctx, c, u, 2<<20)
	if err != nil {
		return "", fmt.Errorf("resolve release %s: %w", ver, err)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(raw, &rel); err != nil || strings.TrimSpace(rel.TagName) == "" {
		return "", errors.New("release metadata missing tag_name")
	}
	return strings.TrimSpace(rel.TagName), nil
}

func fetchBytes(ctx context.Context, c *http.Client, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func findChecksum(raw []byte, asset string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum entry for %s not found in checksums.txt", asset)
}

func extractBinaryFromTarGz(archive []byte, binName string) ([]byte, error) {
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
			return io.ReadAll(io.LimitReader(tr, maxArchiveBytes))
		}
	}
	return nil, fmt.Errorf("binary %q not found inside archive", binName)
}

func atomicReplaceWithRollback(ctx context.Context, target string, binBytes []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".nezia-ota-*")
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

	// Self-check new binary before touching active executable.
	if out, chkErr := exec.CommandContext(ctx, tmpPath, "version").CombinedOutput(); chkErr != nil { //nolint:gosec // verified SHA-256 OTA binary
		_ = os.Remove(tmpPath)
		return fmt.Errorf("new binary self-check failed (kept existing): %w (%s)", chkErr, strings.TrimSpace(string(out)))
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
		return fmt.Errorf("activate upgraded binary: %w", err)
	}
	_ = os.Remove(bakPath)
	return nil
}
