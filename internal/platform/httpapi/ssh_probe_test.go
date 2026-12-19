// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestSSHProbeAndTOFUBootstrapAPI(t *testing.T) {
	t.Parallel()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	expectedFP := ssh.FingerprintSHA256(signer.PublicKey())

	var (
		mu       sync.Mutex
		recorded []struct{ cmd, stdin string }
	)
	sshCfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == "probe-pass" {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("bad password")
		},
	}
	sshCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake ssh: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			raw, accErr := ln.Accept()
			if accErr != nil {
				return
			}
			go serveFakeProbeSSH(raw, sshCfg, &mu, &recorded)
		}
	}()
	sshPort := ln.Addr().(*net.TCPAddr).Port

	dir := t.TempDir()
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, "ssh.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	key, _ := auth.GenerateMasterKey()
	sealer, _ := auth.NewSealer(key)
	srv := New(&Config{
		PKIDir:          filepath.Join(dir, "pki"),
		BackupDir:       filepath.Join(dir, "backups"),
		ServiceToken:    "svc-test-token",
		AllowPrivateSSH: true,
	}, db, sealer, plugins.NewBus(), nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	hdr := map[string]string{"X-Service-Token": "svc-test-token"}

	// 1. Read-only probe detects existing Amnezia Docker container and returns TOFU fingerprint.
	probeResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/ssh/probe", map[string]any{
		"host": "127.0.0.1", "port": sshPort, "user": "root", "password": "probe-pass",
	}, hdr, nil)
	var probeOut SSHProbeResult
	_ = json.NewDecoder(probeResp.Body).Decode(&probeOut)
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusOK || probeOut.HostKeySHA256 != expectedFP {
		t.Fatalf("probe failed: status=%d fp=%q want=%q", probeResp.StatusCode, probeOut.HostKeySHA256, expectedFP)
	}
	if probeOut.RecommendedEngine != "docker" || !probeOut.RecommendedSafeMerge || len(probeOut.AmneziaContainers) != 1 {
		t.Fatalf("unexpected probe recommendation: %+v", probeOut)
	}

	// 2. Role/engine constraint rejects docker for entry role.
	badRole := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/enrol", map[string]any{
		"name": "bad-entry", "role": "entry", "engine": "docker",
	}, hdr, nil)
	_ = badRole.Body.Close()
	if badRole.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for entry+docker, got %d", badRole.StatusCode)
	}

	// 3. Mismatched fingerprint is rejected and rolls back node creation.
	badFP := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/ssh/bootstrap", map[string]any{
		"name": "node-badfp", "role": "standalone", "engine": "docker", "safe_merge": true,
		"host": "127.0.0.1", "port": sshPort, "user": "root", "password": "probe-pass",
		"expected_host_key_sha256": "SHA256:wrong", "control_plane_url": "https://198.51.100.10:8443",
	}, hdr, nil)
	_ = badFP.Body.Close()
	if badFP.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 on fingerprint mismatch, got %d", badFP.StatusCode)
	}
	if _, getErr := db.GetNodeByName(context.Background(), "node-badfp"); getErr == nil {
		t.Fatal("failed SSH bootstrap must roll back created node")
	}

	// 4. Valid pinned fingerprint bootstraps node and streams token via stdin only.
	okBoot := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/ssh/bootstrap", map[string]any{
		"name": "lite-vds-1", "role": "standalone", "engine": "docker", "safe_merge": true,
		"host": "127.0.0.1", "port": sshPort, "user": "root", "password": "probe-pass",
		"expected_host_key_sha256": expectedFP, "control_plane_url": "https://198.51.100.10:8443",
	}, hdr, nil)
	_ = okBoot.Body.Close()
	if okBoot.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on valid SSH bootstrap, got %d", okBoot.StatusCode)
	}

	mu.Lock()
	defer mu.Unlock()
	foundEnv := false
	for _, rec := range recorded {
		if strings.Contains(rec.stdin, "NEZIA_AGENT_TOKEN=") {
			foundEnv = true
		}
		if strings.Contains(rec.cmd, "NEZIA_AGENT_TOKEN=") {
			t.Fatalf("secret leaked in SSH cmd: %s", rec.cmd)
		}
	}
	if !foundEnv {
		t.Fatal("expected NEZIA_AGENT_TOKEN streamed over stdin")
	}
}

func serveFakeProbeSSH(raw net.Conn, cfg *ssh.ServerConfig, mu *sync.Mutex, recorded *[]struct{ cmd, stdin string }) {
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
					if strings.Contains(cmd, "OS=%s") {
						_, _ = io.WriteString(ch, "OS=Debian GNU/Linux 13\nKERNEL=6.12.1\nARCH=x86_64\nRAM_MB=1024\nAWG_KMOD=0\nDOCKER=1\nAMNEZIA=amnezia-awg2\nHOST_AWG=\nAGENT=0\n")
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
