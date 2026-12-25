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
	"github.com/NeziaProject/nezia/internal/platform/pki"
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
	assertRecordedSSHBootstrap(t, recorded)
}

func assertRecordedSSHBootstrap(t *testing.T, recorded []struct{ cmd, stdin string }) {
	t.Helper()
	var (
		foundEnv   bool
		envStdin   string
		foundUnit  bool
		unitStdin  string
		foundCA    bool
		foundCert  bool
		foundKey   bool
		installCmd string
	)
	for _, rec := range recorded {
		if strings.Contains(rec.stdin, "NEZIA_AGENT_TOKEN=") {
			foundEnv = true
			envStdin = rec.stdin
		}
		if strings.Contains(rec.cmd, "NEZIA_AGENT_TOKEN=") {
			t.Fatalf("secret leaked in SSH cmd: %s", rec.cmd)
		}
		if strings.Contains(rec.cmd, "/etc/systemd/system/nezia-agent.service") {
			foundUnit = true
			unitStdin = rec.stdin
		}
		if strings.Contains(rec.cmd, "/etc/nezia/pki/ca.crt") && strings.Contains(rec.stdin, "BEGIN CERTIFICATE") {
			foundCA = true
		}
		if strings.Contains(rec.cmd, "/etc/nezia/pki/agent.crt") && strings.Contains(rec.stdin, "BEGIN CERTIFICATE") {
			foundCert = true
		}
		if strings.Contains(rec.cmd, "/etc/nezia/pki/agent.key") && strings.Contains(rec.stdin, "BEGIN EC PRIVATE KEY") {
			foundKey = true
		}
		if strings.Contains(rec.cmd, "--agent-only") {
			installCmd = rec.cmd
		}
	}
	if !foundEnv {
		t.Fatal("expected NEZIA_AGENT_TOKEN streamed over stdin")
	}
	if !foundUnit {
		t.Fatal("expected /etc/systemd/system/nezia-agent.service to be created over SSH")
	}
	if strings.Contains(unitStdin, "SupplementaryGroups=nezia") {
		t.Fatalf("remote nezia-agent.service must not require local group 'nezia':\n%s", unitStdin)
	}
	if !strings.Contains(unitStdin, "ExecStart=/usr/local/bin/nezia-agent") {
		t.Fatalf("remote nezia-agent.service must invoke standalone /usr/local/bin/nezia-agent:\n%s", unitStdin)
	}
	if !foundCA || !foundCert || !foundKey {
		t.Fatalf("expected mTLS certs streamed to /etc/nezia/pki (ca=%v cert=%v key=%v)", foundCA, foundCert, foundKey)
	}
	if !strings.Contains(envStdin, "NEZIA_CA_CERT=/etc/nezia/pki/ca.crt") ||
		!strings.Contains(envStdin, "NEZIA_CLIENT_CERT=/etc/nezia/pki/agent.crt") ||
		!strings.Contains(envStdin, "NEZIA_CLIENT_KEY=/etc/nezia/pki/agent.key") {
		t.Fatalf("expected mTLS env vars in agent.env, got:\n%s", envStdin)
	}
	if installCmd == "" {
		t.Fatal("expected remote install command running --agent-only")
	}
	if strings.Contains(installCmd, "| bash") {
		t.Fatalf("install command must not pipe curl directly into bash without fail-fast download:\n%s", installCmd)
	}
	if !strings.Contains(installCmd, "command -v curl") || !strings.Contains(installCmd, "set -eu") {
		t.Fatalf("install command must guard missing curl with set -eu:\n%s", installCmd)
	}
	if !strings.Contains(installCmd, "systemctl restart nezia-agent.service") {
		t.Fatalf("install command must restart nezia-agent.service to apply updated env/certs:\n%s", installCmd)
	}
}

func TestShouldProvisionMTLSAndInstallURLValidation(t *testing.T) {
	t.Parallel()
	mgr := &pki.Manager{Dir: t.TempDir()}

	mtlsCases := []struct {
		name         string
		endpointURL  string
		publicDomain string
		mgr          *pki.Manager
		want         bool
	}{
		{"fleet ip mtls port", "https://198.51.100.10:8443", "", mgr, true},
		{"vpn-first ip", "https://10.200.10.1", "", mgr, true},
		{"public domain on 8443 mtls", "https://vpn.example.com:8443", "vpn.example.com", mgr, true},
		{"public acme domain default 443", "https://vpn.example.com", "vpn.example.com", mgr, false},
		{"public acme domain explicit 443", "https://vpn.example.com:443", "vpn.example.com", mgr, false},
		{"plain http", "http://127.0.0.1:8000", "", mgr, false},
		{"no pki dir", "https://198.51.100.10:8443", "", &pki.Manager{}, false},
	}
	for _, tc := range mtlsCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldProvisionMTLS(tc.endpointURL, tc.publicDomain, tc.mgr); got != tc.want {
				t.Fatalf("shouldProvisionMTLS(%q, %q) = %v, want %v", tc.endpointURL, tc.publicDomain, got, tc.want)
			}
		})
	}

	if _, err := buildRemoteAgentInstallCmd("https://example.com/install.sh; rm -rf /"); err == nil {
		t.Fatal("expected shell metacharacters in install URL to be rejected")
	}
	if _, err := buildRemoteAgentInstallCmd("file:///etc/passwd"); err == nil {
		t.Fatal("expected non-http(s) scheme to be rejected")
	}
}

func TestDefaultAgentURLAndProvisioningResultEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, "events.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	key, _ := auth.GenerateMasterKey()
	sealer, _ := auth.NewSealer(key)
	srv := New(&Config{
		PKIDir:       filepath.Join(dir, "pki"),
		BackupDir:    filepath.Join(dir, "backups"),
		ServiceToken: "svc-test-token",
		MTLSAddr:     "198.51.100.10:8443",
	}, db, sealer, plugins.NewBus(), nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	hdr := map[string]string{"X-Service-Token": "svc-test-token"}

	// 1. Enrol a node and verify GET /api/v1/nodes exposes default_agent_url.
	enrolResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/enrol", map[string]any{
		"name": "eu-1", "role": "standalone", "engine": "kernel",
	}, hdr, nil)
	var enrolBody struct {
		Node struct {
			ID string `json:"id"`
		} `json:"node"`
		AgentToken string `json:"agent_token"`
	}
	_ = json.NewDecoder(enrolResp.Body).Decode(&enrolBody)
	_ = enrolResp.Body.Close()

	listResp := doJSON(t, http.MethodGet, ts.URL+"/api/v1/nodes", nil, hdr, nil)
	var listBody struct {
		DefaultAgentURL string `json:"default_agent_url"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listBody)
	_ = listResp.Body.Close()
	if listBody.DefaultAgentURL != "https://198.51.100.10:8443" {
		t.Fatalf("default_agent_url = %q, want https://198.51.100.10:8443", listBody.DefaultAgentURL)
	}

	// 2. Harden node and submit agent report with provisioning_results -> recorded in fleet_events.
	hResp := doJSON(t, http.MethodPost, ts.URL+"/api/v1/nodes/"+enrolBody.Node.ID+"/harden", nil, hdr, nil)
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("harden status = %d", hResp.StatusCode)
	}

	repResp := doJSON(t, http.MethodPost, ts.URL+"/agent/v1/report", map[string]any{
		"reconciled_generation": 2,
		"health":                "healthy",
		"provisioning_results": []map[string]any{
			{"generation": 2, "ok": true, "detail": "d47:net.ipv4.tcp_congestion_control=bbr,nft:d47-cve-2026-98432"},
		},
	}, map[string]string{"X-Node-Token": enrolBody.AgentToken}, nil)
	_ = repResp.Body.Close()
	if repResp.StatusCode != http.StatusOK {
		t.Fatalf("report status = %d", repResp.StatusCode)
	}

	evs, err := db.ListFleetEvents(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("ListFleetEvents: %v", err)
	}
	var sawQueued, sawApplied bool
	for _, ev := range evs {
		if ev.Kind == "harden_queued" {
			sawQueued = true
		}
		if ev.Kind == "node_reconcile" && strings.Contains(ev.Message, "nft:d47-cve-2026-98432") {
			sawApplied = true
		}
	}
	if !sawQueued || !sawApplied {
		t.Fatalf("expected harden_queued & node_reconcile events, got %+v", evs)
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
