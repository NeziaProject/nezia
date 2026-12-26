// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/audit"
)

// LocalProbe summarizes the host environment before running interactive or scripted bootstrap.
type LocalProbe struct {
	OS                     string
	Kernel                 string
	CandidateKernel        string
	KernelHeadersAvailable *bool
	Arch                   string
	RAMMB                  int64
	SwapMB                 int64
	PublicIP               string
	SSHPort                int
	HasAWGKmod             bool
	HasDocker              bool
	DockerVPNs             []string
	HostVPNs               []string
	HasLegacyVPN           bool
	XrayOnly               bool
	HasNezia               bool
	HasAgent               bool
	ExistingVPNGatewayIP   string
}

// ProbeLocalHost inspects the local Linux server in read-only mode (~1s).
func ProbeLocalHost(ctx context.Context) *LocalProbe {
	sa := audit.InspectSystem(ctx)
	p := &LocalProbe{
		OS:                     readPrettyOS(),
		Kernel:                 sa.KernelVersion,
		CandidateKernel:        sa.CandidateKernel,
		KernelHeadersAvailable: sa.KernelHeadersAvailable,
		Arch:                   runtime.GOARCH,
		RAMMB:                  sa.RAMTotalMB,
		SwapMB:                 sa.SwapTotalMB,
		HasAWGKmod:             sa.AWGKmodLoaded,
		HasDocker:              sa.DockerPresent,
		SSHPort:                sa.SSHPort,
	}
	if p.SSHPort == 0 {
		p.SSHPort = 22
	}

	if ip, port := ParseSSHConnection(os.Getenv("SSH_CONNECTION")); ip != "" {
		p.PublicIP = ip
		if port > 0 {
			p.SSHPort = port
		}
	}
	if p.PublicIP == "" {
		p.PublicIP = detectDefaultRouteIP(ctx)
	}
	if p.HasDocker {
		p.DockerVPNs = detectDockerVPNContainers(ctx)
	}
	p.HostVPNs = detectHostVPNConfigs()
	p.HasLegacyVPN = detectLegacyLocalVPN(ctx, p.DockerVPNs)
	p.XrayOnly = isXrayOnlyVPN(p.DockerVPNs, p.HostVPNs)
	p.HasNezia = exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "nezia").Run() == nil
	p.HasAgent = exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "nezia-agent").Run() == nil
	p.ExistingVPNGatewayIP = detectExistingVPNGateway(ctx)
	return p
}

// ParseSSHConnection extracts the server IP and SSH port from $SSH_CONNECTION
// ("<client_ip> <client_port> <server_ip> <server_port>").
func ParseSSHConnection(raw string) (serverIP string, serverPort int) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) < 4 {
		return "", 0
	}
	ip := net.ParseIP(fields[2])
	if ip == nil {
		return "", 0
	}
	port, err := strconv.Atoi(fields[3])
	if err != nil || port < 1 || port > 65535 {
		port = 0
	}
	return ip.String(), port
}

func readPrettyOS() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return runtime.GOOS
}

func detectDefaultRouteIP(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "ip", "-4", "route", "get", "1.1.1.1").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "src" {
			if ip := net.ParseIP(fields[i+1]); ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

func detectDockerVPNContainers(ctx context.Context) []string {
	out, err := exec.CommandContext(ctx, "docker", "ps", "--format", "{{.Names}}").Output()
	if err != nil {
		return nil
	}
	var found []string
	for line := range strings.SplitSeq(string(out), "\n") {
		name := strings.TrimSpace(line)
		low := strings.ToLower(name)
		if name != "" && (strings.Contains(low, "amnezia") || strings.Contains(low, "awg") || strings.Contains(low, "xray")) {
			found = append(found, name)
		}
	}
	return found
}

func detectHostVPNConfigs() []string {
	var found []string
	for _, pattern := range []string{"/etc/amnezia/amneziawg/*.conf", "/etc/wireguard/*.conf"} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			base := strings.TrimSuffix(filepath.Base(m), ".conf")
			if base != "" {
				found = append(found, base)
			}
		}
	}
	return found
}

func detectExistingVPNGateway(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "ip", "-4", "-o", "addr", "show").Output()
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		iface := fields[1]
		if !strings.HasPrefix(iface, "awg") && !strings.HasPrefix(iface, "wg") {
			continue
		}
		ipStr, _, _ := strings.Cut(fields[3], "/")
		if ip := net.ParseIP(ipStr); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

// RecommendedMode returns the cleanest default installation mode for this host.
func (p *LocalProbe) RecommendedMode() string {
	if len(p.DockerVPNs) > 0 {
		return "docker"
	}
	if len(p.HostVPNs) > 0 {
		return "host-merge"
	}
	if !p.HasAWGKmod && p.KernelHeadersAvailable != nil && !*p.KernelHeadersAvailable {
		return "userspace"
	}
	return "kernel"
}

func isXrayOnlyVPN(dockerVPNs, hostVPNs []string) bool {
	if len(dockerVPNs) == 0 || len(hostVPNs) > 0 {
		return false
	}
	for _, name := range dockerVPNs {
		if !strings.Contains(strings.ToLower(name), "xray") {
			return false
		}
	}
	return true
}

func detectLegacyLocalVPN(ctx context.Context, dockerVPNs []string) bool {
	if wgFiles, _ := filepath.Glob("/etc/wireguard/*.conf"); len(wgFiles) > 0 {
		return true
	}
	awgFiles, _ := filepath.Glob("/etc/amnezia/amneziawg/*.conf")
	for _, f := range awgFiles {
		if b, err := os.ReadFile(f); err == nil && !strings.Contains(string(b), "HeaderProtectionKey") {
			return true
		}
	}
	for _, c := range dockerVPNs {
		if c == "amnezia-awg" {
			return true
		}
		if c == "amnezia-awg2" {
			out, err := exec.CommandContext(ctx, "docker", "exec", c, "cat", "/opt/amnezia/awg/awg0.conf").Output()
			if err == nil && !strings.Contains(string(out), "HeaderProtectionKey") {
				return true
			}
		}
	}
	return false
}
