// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/NeziaProject/nezia/internal/core/auth"
)

// SSHBootstrapConfig configures a one-shot use-and-discard TOFU SSH node enrolment (ADR-0006).
type SSHBootstrapConfig struct {
	Host                  string
	Port                  int
	User                  string
	Password              string
	PrivateKeyPEM         []byte
	ExpectedHostKeySHA256 string
	AllowPrivateIP        bool
	EndpointURL           string
	AgentToken            string
	InstallScriptURL      string
}

// RunEnrolSSH executes `nezia enrol-ssh` for one-shot TOFU remote agent installation.
func RunEnrolSSH(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia enrol-ssh", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg SSHBootstrapConfig
	probeOnly := false
	keyPath := ""
	fs.StringVar(&cfg.Host, "host", "", "Remote VDS hostname or IP")
	fs.IntVar(&cfg.Port, "port", 22, "SSH port")
	fs.StringVar(&cfg.User, "user", "root", "SSH username")
	fs.StringVar(&keyPath, "key", "", "Path to SSH private key")
	fs.StringVar(&cfg.ExpectedHostKeySHA256, "fingerprint", "", "Expected SHA256:... host key fingerprint (TOFU)")
	fs.StringVar(&cfg.EndpointURL, "endpoint", "", "Control Plane URL for remote nezia-agent")
	fs.StringVar(&cfg.AgentToken, "token", os.Getenv("NEZIA_AGENT_TOKEN"), "One-time node agent token")
	fs.BoolVar(&cfg.AllowPrivateIP, "allow-private", false, "Allow RFC1918/loopback targets (lab testing)")
	fs.BoolVar(&probeOnly, "probe", false, "Only probe and print remote SSH host key fingerprint")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if keyPath != "" {
		pemBytes, err := os.ReadFile(keyPath)
		if err != nil {
			NewPrinter(stderr).Err("read ssh key: %v", err)
			return 1
		}
		cfg.PrivateKeyPEM = pemBytes
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	p := NewPrinter(stdout)

	if probeOnly {
		fp, err := ProbeSSHHostKey(ctx, cfg.Host, cfg.Port, cfg.AllowPrivateIP)
		if err != nil {
			NewPrinter(stderr).Err("ssh probe failed: %v", err)
			return 1
		}
		p.OK("Remote SSH host fingerprint: %s", fp)
		return 0
	}
	if err := RunSSHBootstrap(ctx, &cfg, stdout); err != nil {
		NewPrinter(stderr).Err("ssh bootstrap failed: %v", err)
		return 1
	}
	return 0
}

// ProbeSSHHostKey connects over TCP/SSH solely to retrieve the remote SHA-256 host fingerprint (TOFU).
func ProbeSSHHostKey(ctx context.Context, host string, port int, allowPrivate bool) (string, error) {
	addr, err := validateSSHTarget(ctx, host, port, allowPrivate)
	if err != nil {
		return "", err
	}
	var gotFP string
	stopErr := errors.New("probe-complete")
	cfg := &ssh.ClientConfig{
		User:    "root",
		Timeout: 8 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			gotFP = ssh.FingerprintSHA256(key)
			return stopErr
		},
	}
	conn, err := dialContextSSH(ctx, addr, cfg)
	if conn != nil {
		_ = conn.Close()
	}
	if gotFP != "" {
		return gotFP, nil
	}
	return "", fmt.Errorf("probe host key %s: %w", addr, err)
}

// RunSSHBootstrap verifies the pinned TOFU host key and streams agent.env via stdin (never CLI args).
func RunSSHBootstrap(ctx context.Context, cfg *SSHBootstrapConfig, out io.Writer) error {
	if strings.TrimSpace(cfg.ExpectedHostKeySHA256) == "" {
		return errors.New("expected SSH host key fingerprint is required (run with --probe first)")
	}
	if strings.TrimSpace(cfg.EndpointURL) == "" || strings.TrimSpace(cfg.AgentToken) == "" {
		return errors.New("endpoint and agent token are required")
	}
	addr, err := validateSSHTarget(ctx, cfg.Host, cfg.Port, cfg.AllowPrivateIP)
	if err != nil {
		return err
	}
	authMethods, err := buildSSHAuth(cfg)
	if err != nil {
		return err
	}

	pinnedFP := strings.TrimSpace(cfg.ExpectedHostKeySHA256)
	sshCfg := &ssh.ClientConfig{
		User:    defaultStr(cfg.User, "root"),
		Auth:    authMethods,
		Timeout: 12 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			got := ssh.FingerprintSHA256(key)
			if !auth.EqualConstantTime(got, pinnedFP) {
				return fmt.Errorf("SSH host key mismatch: expected %s, got %s", pinnedFP, got)
			}
			return nil
		},
	}

	client, err := dialContextSSH(ctx, addr, sshCfg)
	if err != nil {
		return fmt.Errorf("ssh connect %s: %w", addr, err)
	}
	defer func() { _ = client.Close() }()

	// Stream secrets strictly via stdin (never visible in remote `ps` command lines).
	envPayload := RenderEnvFile([][2]string{
		{"NEZIA_ENDPOINT", cfg.EndpointURL},
		{"NEZIA_AGENT_TOKEN", cfg.AgentToken},
	})
	unitPayload := RenderAgentUnit(&AgentUnitConfig{
		BinPath: "/usr/local/bin/nezia-agent",
		EnvFile: "/etc/nezia/agent.env",
		Remote:  true,
	})
	if runErr := runRemoteStdin(client, "mkdir -p /etc/nezia && umask 077 && cat > /etc/nezia/agent.env && (rm -f /etc/nezia-agent/agent.env /usr/bin/nezia-agent 2>/dev/null || true)", envPayload); runErr != nil {
		return fmt.Errorf("stream agent.env: %w", runErr)
	}
	if runErr := runRemoteStdin(client, "cat > /etc/systemd/system/nezia-agent.service", unitPayload); runErr != nil {
		return fmt.Errorf("stream agent unit: %w", runErr)
	}

	installURL := defaultStr(cfg.InstallScriptURL, "https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh")
	installCmd, err := BuildRemoteAgentInstallCmd(installURL)
	if err != nil {
		return err
	}
	if runErr := runRemoteStdin(client, installCmd, ""); runErr != nil {
		return fmt.Errorf("install remote agent: %w", runErr)
	}
	NewPrinter(out).OK("Remote node %s bootstrapped via TOFU SSH (%s)", cfg.Host, pinnedFP)
	return nil
}

func validateSSHTarget(ctx context.Context, host string, port int, allowPrivate bool) (string, error) {
	h := strings.TrimSpace(host)
	if h == "" || port < 1 || port > 65535 {
		return "", errors.New("invalid SSH target host or port")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("resolve host %s: %w", h, err)
	}
	ip := ips[0].IP
	if !allowPrivate && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return "", fmt.Errorf("refusing SSH to non-public IP %s (pass --allow-private for lab hosts)", ip.String())
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

func buildSSHAuth(cfg *SSHBootstrapConfig) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if len(cfg.PrivateKeyPEM) > 0 {
		signer, err := ssh.ParsePrivateKey(cfg.PrivateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse ssh private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if cfg.Password != "" {
		methods = append(methods, ssh.Password(cfg.Password))
	}
	if len(methods) == 0 {
		return nil, errors.New("SSH authentication requires private key or password")
	}
	return methods, nil
}

func dialContextSSH(ctx context.Context, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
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

func runRemoteStdin(client *ssh.Client, cmd, stdinData string) error {
	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer func() { _ = sess.Close() }()
	if stdinData != "" {
		sess.Stdin = strings.NewReader(stdinData)
	}
	var stderr bytes.Buffer
	sess.Stderr = &stderr
	if err := sess.Run(cmd); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
