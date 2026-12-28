// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmp.Chmod(0o755)
	_ = tmp.Close()

	if out, chkErr := exec.CommandContext(ctx, tmpPath, "version").CombinedOutput(); chkErr != nil { //nolint:gosec // verified SHA-256 OTA binary
		_ = os.Remove(tmpPath)
		return fmt.Errorf("self-check failed: %w (%s)", chkErr, strings.TrimSpace(string(out)))
	}

	// Single atomic POSIX rename(2): zero window where target binary is missing (H-04).
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace binary: %w", err)
	}
	return nil
}

func otaRedirectPolicy(extraHost string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many OTA redirects")
		}
		if req.URL.Scheme != "https" {
			return fmt.Errorf("refusing non-HTTPS OTA redirect to %s", req.URL.Scheme)
		}
		h := strings.ToLower(req.URL.Hostname())
		if h == "github.com" || h == "objects.githubusercontent.com" || h == "release-assets.githubusercontent.com" || (extraHost != "" && h == extraHost) {
			return nil
		}
		return fmt.Errorf("refusing OTA redirect to untrusted host %q", h)
	}
}
