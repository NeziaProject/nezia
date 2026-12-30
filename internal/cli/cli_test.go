// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/cli"
)

func TestPrivilegeSeparatedSystemdUnitsAndDryRunBootstrap(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	err := cli.ExecuteBootstrap(context.Background(), &cli.BootstrapOptions{
		Lite:      true,
		Domain:    "vpn.example.test",
		NodeName:  "test-node",
		DataDir:   "/var/lib/nezia",
		ConfigDir: "/etc/nezia",
		BinPath:   "/usr/local/bin/nezia",
		DryRun:    true,
	}, &buf)
	if err != nil {
		t.Fatalf("dry-run bootstrap failed: %v", err)
	}
	out := buf.String()
	// Privilege separation invariants (ADR-0011 §2):
	// nezia.service runs as User=nezia and NEVER has CAP_NET_ADMIN.
	serveSection, agentSection, ok := strings.Cut(out, "--- nezia-agent.service ---")
	if !ok {
		t.Fatalf("expected both systemd units in dry-run output:\n%s", out)
	}
	if !strings.Contains(serveSection, "User=nezia") || strings.Contains(serveSection, "CAP_NET_ADMIN") {
		t.Fatalf("nezia.service violated privilege separation:\n%s", serveSection)
	}
	if !strings.Contains(serveSection, "CAP_NET_BIND_SERVICE") {
		t.Fatalf("expected CAP_NET_BIND_SERVICE when --domain is set:\n%s", serveSection)
	}
	if !strings.Contains(agentSection, "SupplementaryGroups=nezia docker") || !strings.Contains(agentSection, "CAP_NET_ADMIN") {
		t.Fatalf("nezia-agent.service missing expected groups/caps:\n%s", agentSection)
	}

	var ubuf bytes.Buffer
	if err := cli.ExecuteUninstall(context.Background(), &cli.UninstallOptions{
		KeepVPN:   true,
		PurgeData: false,
		DataDir:   "/var/lib/nezia",
		ConfigDir: "/etc/nezia",
		DryRun:    true,
	}, &ubuf); err != nil {
		t.Fatalf("dry-run uninstall failed: %v", err)
	}
	if !strings.Contains(ubuf.String(), "remain untouched") {
		t.Fatalf("expected --keep-vpn reassurance, got:\n%s", ubuf.String())
	}

	var ubufDrop bytes.Buffer
	if err := cli.ExecuteUninstall(context.Background(), &cli.UninstallOptions{
		KeepVPN:   false,
		PurgeData: false,
		DataDir:   "/var/lib/nezia",
		ConfigDir: "/etc/nezia",
		DryRun:    true,
	}, &ubufDrop); err != nil {
		t.Fatalf("dry-run uninstall keep-vpn=false failed: %v", err)
	}
	if !strings.Contains(ubufDrop.String(), "awg-quick@*.service") {
		t.Fatalf("expected awg-quick@*.service teardown notice when keep-vpn=false, got:\n%s", ubufDrop.String())
	}
}

func TestOTAUpdateSHA256VerificationAndRollback(t *testing.T) {
	t.Parallel()
	const ver = "2.1.0"
	asset := fmt.Sprintf("nezia_%s_%s_%s.tar.gz", ver, runtime.GOOS, runtime.GOARCH)

	goodScript := []byte("#!/bin/sh\necho nezia v2.1.0\n")
	badScript := []byte("#!/bin/sh\nexit 1\n")
	goodTar := buildTarGz(t, "nezia", goodScript)
	badTar := buildTarGz(t, "nezia", badScript)

	var (
		mu          sync.Mutex
		activeTar   = goodTar
		tamperCheck = false
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tarBytes := activeTar
		tamper := tamperCheck
		mu.Unlock()
		switch r.URL.Path {
		case "/repos/NeziaProject/nezia/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v2.1.0"}`))
		case "/NeziaProject/nezia/releases/download/v2.1.0/checksums.txt":
			sum := sha256.Sum256(tarBytes)
			h := hex.EncodeToString(sum[:])
			if tamper {
				h = strings.Repeat("0", 64)
			}
			_, _ = fmt.Fprintf(w, "%s  %s\n", h, asset)
		case "/NeziaProject/nezia/releases/download/v2.1.0/" + asset:
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	target := filepath.Join(t.TempDir(), "nezia")
	origContent := []byte("#!/bin/sh\necho nezia v2.0.0\n")
	if err := os.WriteFile(target, origContent, 0o755); err != nil {
		t.Fatalf("seed target: %v", err)
	}

	baseOpts := func() *cli.UpdateOptions {
		return &cli.UpdateOptions{
			Repo: "NeziaProject/nezia", Version: "latest", BinaryName: "nezia",
			TargetPath: target, APIBase: ts.URL, DownloadBase: ts.URL,
			HTTPClient: ts.Client(), SkipRestart: true,
		}
	}

	// 1. Fail-closed on SHA-256 mismatch
	mu.Lock()
	tamperCheck = true
	mu.Unlock()
	var out bytes.Buffer
	if err := cli.ExecuteUpdate(context.Background(), baseOpts(), &out); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got: %v", err)
	}

	// 2. Fail-closed self-check preserves original binary on broken OTA payload
	mu.Lock()
	tamperCheck = false
	activeTar = badTar
	mu.Unlock()
	if err := cli.ExecuteUpdate(context.Background(), baseOpts(), &out); err == nil || !strings.Contains(err.Error(), "self-check failed") {
		t.Fatalf("expected self-check failure, got: %v", err)
	}
	gotOrig, _ := os.ReadFile(target)
	if !bytes.Equal(gotOrig, origContent) {
		t.Fatalf("existing binary was corrupted after failed self-check")
	}

	// 3. Valid SHA-256 + passing self-check replaces binary cleanly
	mu.Lock()
	activeTar = goodTar
	mu.Unlock()
	if err := cli.ExecuteUpdate(context.Background(), baseOpts(), &out); err != nil {
		t.Fatalf("expected clean OTA upgrade, got: %v", err)
	}
	gotNew, _ := os.ReadFile(target)
	if !bytes.Equal(gotNew, goodScript) {
		t.Fatalf("upgraded binary mismatch: got %q", string(gotNew))
	}
}

func TestSSHTOFUPinningAntiSSRFAndStdinSecrets(t *testing.T) {
	t.Parallel()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	expectedFP := ssh.FingerprintSHA256(hostSigner.PublicKey())

	var (
		mu       sync.Mutex
		recorded []struct{ cmd, stdin string }
	)
	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == "lab-pass" {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("bad pass")
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()

	go func() {
		for {
			raw, accErr := ln.Accept()
			if accErr != nil {
				return
			}
			go serveFakeSSH(raw, srvCfg, &mu, &recorded)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)

	// 1. SSRF guard blocks loopback unless AllowPrivateIP is explicitly set
	if _, probeErr := cli.ProbeSSHHostKey(context.Background(), "127.0.0.1", tcpAddr.Port, false); probeErr == nil {
		t.Fatalf("expected SSRF guard to reject 127.0.0.1 when allowPrivate=false")
	}

	// 2. TOFU Probe retrieves exact SHA-256 fingerprint
	fp, err := cli.ProbeSSHHostKey(context.Background(), "127.0.0.1", tcpAddr.Port, true)
	if err != nil || fp != expectedFP {
		t.Fatalf("probe mismatch: got=%q want=%q err=%v", fp, expectedFP, err)
	}

	// 3. Mismatched fingerprint MUST be rejected (anti-MITM)
	var out bytes.Buffer
	const secretToken = "tok-super-secret-agent-value"
	err = cli.RunSSHBootstrap(context.Background(), &cli.SSHBootstrapConfig{
		Host: "127.0.0.1", Port: tcpAddr.Port, User: "root", Password: "lab-pass",
		ExpectedHostKeySHA256: "SHA256:wrongfingerprint", AllowPrivateIP: true,
		EndpointURL: "https://198.51.100.10:8443", AgentToken: secretToken,
	}, &out)
	if err == nil || !strings.Contains(err.Error(), "host key mismatch") {
		t.Fatalf("expected host key mismatch error, got: %v", err)
	}

	// 4. Valid pinned fingerprint streams token strictly over stdin (never in remote command args)
	err = cli.RunSSHBootstrap(context.Background(), &cli.SSHBootstrapConfig{
		Host: "127.0.0.1", Port: tcpAddr.Port, User: "root", Password: "lab-pass",
		ExpectedHostKeySHA256: expectedFP, AllowPrivateIP: true,
		EndpointURL: "https://198.51.100.10:8443", AgentToken: secretToken,
	}, &out)
	if err != nil {
		t.Fatalf("RunSSHBootstrap failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recorded) < 3 {
		t.Fatalf("expected 3 remote SSH commands, got %d", len(recorded))
	}
	sawTokenInStdin := false
	sawRemoteUnit := false
	sawSafeInstall := false
	for _, rec := range recorded {
		if strings.Contains(rec.cmd, secretToken) {
			t.Fatalf("agent token leaked into remote SSH command line: %s", rec.cmd)
		}
		if strings.Contains(rec.stdin, secretToken) {
			sawTokenInStdin = true
		}
		if strings.Contains(rec.cmd, "/etc/systemd/system/nezia-agent.service") {
			sawRemoteUnit = true
			if strings.Contains(rec.stdin, "SupplementaryGroups=nezia") {
				t.Fatalf("remote nezia-agent.service must not require local group 'nezia':\n%s", rec.stdin)
			}
		}
		if strings.Contains(rec.cmd, "--agent-only") {
			if strings.Contains(rec.cmd, "| bash") {
				t.Fatalf("remote install must not pipe curl directly into bash:\n%s", rec.cmd)
			}
			if strings.Contains(rec.cmd, "command -v curl") && strings.Contains(rec.cmd, "set -eu") {
				sawSafeInstall = true
			}
		}
	}
	if !sawTokenInStdin {
		t.Fatalf("expected agent token streamed via stdin")
	}
	if !sawRemoteUnit {
		t.Fatalf("expected remote nezia-agent.service unit streamed via stdin")
	}
	if !sawSafeInstall {
		t.Fatalf("expected curl auto-install and set -eu in remote install command")
	}
}

func serveFakeSSH(raw net.Conn, cfg *ssh.ServerConfig, mu *sync.Mutex, recorded *[]struct{ cmd, stdin string }) {
	defer func() { _ = raw.Close() }()
	_, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, requests, err := newCh.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer func() { _ = ch.Close() }()
			for req := range requests {
				if req.Type == "exec" && len(req.Payload) >= 4 {
					cmdLen := int(req.Payload[0])<<24 | int(req.Payload[1])<<16 | int(req.Payload[2])<<8 | int(req.Payload[3])
					cmd := ""
					if 4+cmdLen <= len(req.Payload) {
						cmd = string(req.Payload[4 : 4+cmdLen])
					}
					_ = req.Reply(true, nil)
					var stdinBuf bytes.Buffer
					if strings.Contains(cmd, "cat >") {
						_, _ = io.Copy(&stdinBuf, ch)
					}
					mu.Lock()
					*recorded = append(*recorded, struct{ cmd, stdin string }{cmd: cmd, stdin: stdinBuf.String()})
					mu.Unlock()
					_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
					return
				}
				_ = req.Reply(false, nil)
			}
		}()
	}
}

func buildTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatalf("tar header: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("tar write: %v", err)
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestMigratePGCLIExportDryRunAndApply(t *testing.T) {
	t.Parallel()
	var out, errBuf bytes.Buffer
	if code := cli.RunMigratePG([]string{"--export-sql"}, &out, &errBuf); code != 0 {
		t.Fatalf("--export-sql exited %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "json_build_object") {
		t.Fatalf("expected SQL export query, got:\n%s", out.String())
	}

	snapPath := filepath.Join(t.TempDir(), "v1.json")
	const minimalJSON = `{"users":[{"installation_uuid":"33333333-3333-4333-8333-333333333333","telegram_id":42,"username":"demo"}],"nodes":[{"id":1,"name":"local","role":"standalone","status":"active","agent_token_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","desired_generation":3,"reported_generation":3}]}`
	if err := os.WriteFile(snapPath, []byte(minimalJSON), 0o600); err != nil {
		t.Fatalf("write minimal snapshot: %v", err)
	}

	dataDir := t.TempDir()
	out.Reset()
	errBuf.Reset()
	if code := cli.RunMigratePG([]string{"--from-json", snapPath, "--data-dir", dataDir, "--dry-run", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("dry-run exited %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"dry_run": true`) {
		t.Fatalf("expected JSON dry-run output, got:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := cli.RunMigratePG([]string{"--from-json", snapPath, "--data-dir", dataDir}, &out, &errBuf); code != 0 {
		t.Fatalf("apply exited %d: %s", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(dataDir, "nezia.db")); err != nil {
		t.Fatalf("expected nezia.db after apply: %v", err)
	}
}

func TestParseSSHConnectionAndCPSGenAndAgentOnlyDryRun(t *testing.T) {
	t.Parallel()
	ip, port := cli.ParseSSHConnection("192.0.2.10 51234 198.51.100.77 5559")
	if ip != "198.51.100.77" || port != 5559 {
		t.Fatalf("ParseSSHConnection = (%q, %d), want (198.51.100.77, 5559)", ip, port)
	}

	var out, errBuf bytes.Buffer
	if code := cli.RunCPSGen([]string{"--preset", "quic", "--sni", "cloudflare.com"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunCPSGen exited %d: %s", code, errBuf.String())
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), "<b 0x") {
		t.Fatalf("unexpected cps-gen output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := cli.RunBootstrap([]string{
		"--agent-only", "--cp-url", "https://198.51.100.1:8443", "--token", "tok-test", "--dry-run",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("agent-only dry-run exited %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "NEZIA_ENDPOINT=https://198.51.100.1:8443") {
		t.Fatalf("expected NEZIA_ENDPOINT in dry-run output:\n%s", out.String())
	}
}

func TestSystemdUnitsForceRestartOnSuccessExitStatus75(t *testing.T) {
	t.Parallel()
	units := map[string]string{
		"RenderAgentUnit(local)":  cli.RenderAgentUnit(&cli.AgentUnitConfig{}),
		"RenderAgentUnit(remote)": cli.RenderAgentUnit(&cli.AgentUnitConfig{Remote: true}),
		"RenderServeUnit":         cli.RenderServeUnit(&cli.ServeUnitConfig{}),
	}
	for _, rel := range []string{"../../deploy/systemd/nezia-agent.service", "../../deploy/systemd/nezia.service"} {
		raw, err := os.ReadFile(rel)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		units[filepath.Base(rel)] = string(raw)
	}
	for name, body := range units {
		if !strings.Contains(body, "Restart=on-failure") {
			t.Errorf("%s: missing Restart=on-failure", name)
		}
		if !strings.Contains(body, "SuccessExitStatus=75 76") {
			t.Errorf("%s: missing SuccessExitStatus=75 76", name)
		}
		// N-7 regression guard: SuccessExitStatus=75 suppresses Restart=on-failure in systemd
		// unless RestartForceExitStatus=75 is also present.
		if !strings.Contains(body, "RestartForceExitStatus=75 76") {
			t.Errorf("%s: missing RestartForceExitStatus=75 76 alongside SuccessExitStatus=75 76", name)
		}
	}
}
