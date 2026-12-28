// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/platform/pki"
)

const defaultAgentInstallURL = "https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh"

type sshBootstrapParams struct {
	Auth         *sshAuthParams
	NodeName     string
	Engine       domain.DataplaneEngine
	ExpectedFP   string
	EndpointURL  string
	AgentToken   string
	InstallURL   string
	PKI          *pki.Manager
	PublicDomain string
}

func bootstrapRemoteSSH(ctx context.Context, params *sshBootstrapParams) error {
	addr, err := validateSSHTarget(ctx, params.Auth.Host, params.Auth.Port, params.Auth.AllowPrivate)
	if err != nil {
		return err
	}
	methods, err := buildSSHAuthMethods(params.Auth.Password, params.Auth.PrivateKeyPEM)
	if err != nil {
		return err
	}
	scriptURL := defaultIfEmpty(params.InstallURL, defaultAgentInstallURL)
	installCmd, err := buildRemoteAgentInstallCmd(scriptURL)
	if err != nil {
		return err
	}

	pinnedFP := strings.TrimSpace(params.ExpectedFP)
	sshCfg := &ssh.ClientConfig{
		User:    defaultIfEmpty(params.Auth.User, "root"),
		Auth:    methods,
		Timeout: 12 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			got := ssh.FingerprintSHA256(key)
			if !auth.EqualConstantTime(got, pinnedFP) {
				return fmt.Errorf("SSH host key mismatch: expected %s, got %s", pinnedFP, got)
			}
			return nil
		},
	}

	client, err := dialSSHContext(ctx, addr, sshCfg)
	if err != nil {
		return fmt.Errorf("ssh connect %s: %w", addr, err)
	}
	defer func() { _ = client.Close() }()

	var envLines strings.Builder
	fmt.Fprintf(&envLines, "NEZIA_ENDPOINT=%s\nNEZIA_AGENT_TOKEN=%s\n",
		strings.TrimSpace(params.EndpointURL), strings.TrimSpace(params.AgentToken))

	if shouldProvisionMTLS(params.EndpointURL, params.PublicDomain, params.PKI) {
		if err := streamRemoteMTLSCerts(client, params.PKI, params.NodeName); err != nil {
			return err
		}
		envLines.WriteString("NEZIA_CA_CERT=/etc/nezia/pki/ca.crt\n")
		envLines.WriteString("NEZIA_CLIENT_CERT=/etc/nezia/pki/agent.crt\n")
		envLines.WriteString("NEZIA_CLIENT_KEY=/etc/nezia/pki/agent.key\n")
	}

	if _, err := execSSHCommand(client, "mkdir -p /etc/nezia && umask 077 && cat > /etc/nezia/agent.env", envLines.String()); err != nil {
		return fmt.Errorf("write agent.env: %w", err)
	}

	unitBody := renderRemoteAgentUnit(params.Engine == domain.EngineDocker)
	if _, err := execSSHCommand(client, "cat > /etc/systemd/system/nezia-agent.service", unitBody); err != nil {
		return fmt.Errorf("write nezia-agent.service: %w", err)
	}

	if _, err := execSSHCommand(client, installCmd, ""); err != nil {
		return fmt.Errorf("install nezia-agent: %w", err)
	}
	return nil
}

func shouldProvisionMTLS(endpointURL, publicDomain string, mgr *pki.Manager) bool {
	if mgr == nil || strings.TrimSpace(mgr.Dir) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(endpointURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return false
	}
	if pub := strings.TrimSpace(publicDomain); pub != "" && strings.EqualFold(u.Hostname(), pub) {
		port := u.Port()
		if port == "" || port == "443" {
			return false
		}
	}
	return true
}

func streamRemoteMTLSCerts(client *ssh.Client, mgr *pki.Manager, nodeName string) error {
	_, _, caPEM, err := mgr.EnsureCA()
	if err != nil {
		return fmt.Errorf("ensure internal CA: %w", err)
	}
	bundle, err := mgr.IssueClientCert(defaultIfEmpty(nodeName, "remote-node"))
	if err != nil {
		return fmt.Errorf("issue agent mTLS cert: %w", err)
	}
	if _, err := execSSHCommand(client, "mkdir -p /etc/nezia/pki && umask 077 && cat > /etc/nezia/pki/ca.crt", string(caPEM)); err != nil {
		return fmt.Errorf("write mTLS ca.crt: %w", err)
	}
	if _, err := execSSHCommand(client, "umask 077 && cat > /etc/nezia/pki/agent.crt", string(bundle.CertPEM)); err != nil {
		return fmt.Errorf("write mTLS agent.crt: %w", err)
	}
	if _, err := execSSHCommand(client, "umask 077 && cat > /etc/nezia/pki/agent.key", string(bundle.KeyPEM)); err != nil {
		return fmt.Errorf("write mTLS agent.key: %w", err)
	}
	return nil
}

func renderRemoteAgentUnit(allowDocker bool) string {
	after := "network-online.target nftables.service"
	if allowDocker {
		after += " docker.service"
	}
	return fmt.Sprintf(`[Unit]
Description=Nezia 2.0 Pull-Only Dataplane Agent (/agent/v1)
Documentation=https://github.com/NeziaProject/nezia
After=%s
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=-/etc/nezia/agent.env
ExecStart=/usr/local/bin/nezia-agent
Restart=on-failure
RestartSec=5s
SuccessExitStatus=75 76
RestartForceExitStatus=75 76
PrivateTmp=yes
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW

[Install]
WantedBy=multi-user.target
`, after)
}

func buildRemoteAgentInstallCmd(scriptURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(scriptURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("agent install script URL must be valid https")
	}
	clean := strings.TrimSpace(scriptURL)
	if strings.ContainsAny(clean, " \t\r\n'\"`$;&|<>\\") {
		return "", errors.New("invalid characters in agent install script URL")
	}
	return fmt.Sprintf(`set -eu
if ! command -v curl >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y -q curl ca-certificates
  elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache curl ca-certificates bash
  else
    echo "ERROR: curl not found and no supported package manager (apt-get/dnf/apk)" >&2
    exit 1
  fi
fi
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
curl --proto '=https' --tlsv1.2 -fsSL '%s' -o "$tmp"
bash "$tmp" --agent-only
rm -f /etc/nezia-agent/agent.env /usr/bin/nezia-agent 2>/dev/null || true
rmdir /etc/nezia-agent 2>/dev/null || true
systemctl daemon-reload
systemctl enable nezia-agent.service
systemctl restart nezia-agent.service`, clean), nil
}
