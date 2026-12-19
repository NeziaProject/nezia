// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/core/auth"
)

// SSHProbeResult summarizes read-only reconnaissance of a remote VDS before enrolment.
type SSHProbeResult struct {
	HostKeySHA256        string   `json:"host_key_sha256"`
	OS                   string   `json:"os"`
	Kernel               string   `json:"kernel"`
	Arch                 string   `json:"arch"`
	RAMMB                int      `json:"ram_mb"`
	HasAWGKmod           bool     `json:"has_awg_kmod"`
	HasDocker            bool     `json:"has_docker"`
	AmneziaContainers    []string `json:"amnezia_containers"`
	HostAWGInterfaces    []string `json:"host_awg_interfaces"`
	HasAgent             bool     `json:"has_agent"`
	RecommendedEngine    string   `json:"recommended_engine"`
	RecommendedSafeMerge bool     `json:"recommended_safe_merge"`
}

type sshAuthParams struct {
	Host          string
	Port          int
	User          string
	Password      string
	PrivateKeyPEM string
	AllowPrivate  bool
}

const remoteProbeScript = `
printf 'OS=%s\n' "$(. /etc/os-release 2>/dev/null && printf '%s' "${PRETTY_NAME:-unknown}" || uname -s)"
printf 'KERNEL=%s\n' "$(uname -r 2>/dev/null || echo unknown)"
printf 'ARCH=%s\n' "$(uname -m 2>/dev/null || echo unknown)"
printf 'RAM_MB=%s\n' "$(awk '/MemTotal:/ {printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo 0)"
printf 'AWG_KMOD=%s\n' "$(lsmod 2>/dev/null | grep -q amneziawg && echo 1 || echo 0)"
printf 'DOCKER=%s\n' "$(command -v docker >/dev/null 2>&1 && echo 1 || echo 0)"
printf 'AMNEZIA=%s\n' "$(docker ps --format '{{.Names}}' 2>/dev/null | grep -iE 'amnezia|awg|xray' | paste -sd, - || true)"
printf 'HOST_AWG=%s\n' "$(ls /etc/amnezia/amneziawg/*.conf 2>/dev/null | xargs -r -n1 basename | sed 's/\.conf$//' | paste -sd, - || true)"
printf 'AGENT=%s\n' "$(systemctl is-active --quiet nezia-agent 2>/dev/null && echo 1 || echo 0)"
`

func probeRemoteSSH(ctx context.Context, p *sshAuthParams) (*SSHProbeResult, error) {
	addr, err := validateSSHTarget(ctx, p.Host, p.Port, p.AllowPrivate)
	if err != nil {
		return nil, err
	}
	methods, err := buildSSHAuthMethods(p.Password, p.PrivateKeyPEM)
	if err != nil {
		return nil, err
	}

	var hostFP string
	sshCfg := &ssh.ClientConfig{
		User:    defaultIfEmpty(p.User, "root"),
		Auth:    methods,
		Timeout: 10 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			hostFP = ssh.FingerprintSHA256(key)
			return nil
		},
	}

	client, err := dialSSHContext(ctx, addr, sshCfg)
	if err != nil {
		return nil, fmt.Errorf("ssh connect %s: %w", addr, err)
	}
	defer func() { _ = client.Close() }()

	out, err := execSSHCommand(client, remoteProbeScript, "")
	if err != nil {
		return nil, fmt.Errorf("remote probe failed: %w", err)
	}
	res := parseProbeOutput(out)
	res.HostKeySHA256 = hostFP
	return res, nil
}

func bootstrapRemoteSSH(ctx context.Context, p *sshAuthParams, expectedFP, endpointURL, agentToken, installURL string) error {
	addr, err := validateSSHTarget(ctx, p.Host, p.Port, p.AllowPrivate)
	if err != nil {
		return err
	}
	methods, err := buildSSHAuthMethods(p.Password, p.PrivateKeyPEM)
	if err != nil {
		return err
	}
	pinnedFP := strings.TrimSpace(expectedFP)
	sshCfg := &ssh.ClientConfig{
		User:    defaultIfEmpty(p.User, "root"),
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

	envBody := fmt.Sprintf("NEZIA_ENDPOINT=%s\nNEZIA_AGENT_TOKEN=%s\n", strings.TrimSpace(endpointURL), strings.TrimSpace(agentToken))
	if _, err := execSSHCommand(client, "mkdir -p /etc/nezia && umask 077 && cat > /etc/nezia/agent.env", envBody); err != nil {
		return fmt.Errorf("write agent.env: %w", err)
	}

	scriptURL := defaultIfEmpty(installURL, "https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh")
	cmd := fmt.Sprintf("curl -fsSL %q | bash -s -- --agent-only && systemctl daemon-reload && systemctl enable --now nezia-agent.service", scriptURL)
	if _, err := execSSHCommand(client, cmd, ""); err != nil {
		return fmt.Errorf("install nezia-agent: %w", err)
	}
	return nil
}

func validateSSHTarget(ctx context.Context, host string, port int, allowPrivate bool) (string, error) {
	h := strings.TrimSpace(host)
	if port == 0 {
		port = 22
	}
	if h == "" || port < 1 || port > 65535 {
		return "", errors.New("invalid SSH host or port")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("resolve host %s: %w", h, err)
	}
	ip := ips[0].IP
	if !allowPrivate && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return "", fmt.Errorf("refusing SSH connection to private/non-public IP %s", ip.String())
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

func buildSSHAuthMethods(password, privateKeyPEM string) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if trimmedKey := strings.TrimSpace(privateKeyPEM); trimmedKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(trimmedKey))
		if err != nil {
			return nil, fmt.Errorf("invalid SSH private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if password != "" {
		methods = append(methods, ssh.Password(password))
	}
	if len(methods) == 0 {
		return nil, errors.New("SSH password or private key is required")
	}
	return methods, nil
}

func dialSSHContext(ctx context.Context, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	var d net.Dialer
	rawConn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

func execSSHCommand(client *ssh.Client, cmd, stdinData string) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer func() { _ = sess.Close() }()
	if stdinData != "" {
		sess.Stdin = strings.NewReader(stdinData)
	}
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	if err := sess.Run(cmd); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%w: %s", err, msg)
		}
		return "", err
	}
	return stdout.String(), nil
}

func defaultIfEmpty(v, def string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return def
}
