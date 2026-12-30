// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"net"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
)

func formatSSHTunnelCmdFor(host string, sshPort int, loopbackAddr string) string {
	h := strings.TrimSpace(host)
	if h == "" {
		h = "<your-vds-ip>"
	}
	lb := strings.TrimSpace(loopbackAddr)
	if lb == "" {
		lb = defaultLoopback
	}
	_, lport, err := net.SplitHostPort(lb)
	if err != nil || lport == "" {
		lport = "8000"
	}
	if sshPort > 0 && sshPort != 22 {
		return "ssh -N -p " + itoa(sshPort) + " -L " + lport + ":" + lb + " root@" + h
	}
	return "ssh -N -L " + lport + ":" + lb + " root@" + h
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func formatVPNWebURL(vpnAddr string) (webURL, ip string) {
	v := strings.TrimSpace(vpnAddr)
	if v == "" {
		return "", ""
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		host = v
		port = "443"
	}
	if host == "" {
		return "", ""
	}
	if port == "" || port == "443" {
		return "https://" + host, host
	}
	return "https://" + net.JoinHostPort(host, port), host
}

func printStatusAccessBlock(ctx context.Context, p *Printer, loopback, envPath string, sys *agentv1.SystemAudit, adopted []agentv1.AdoptedInstance) {
	vals, _ := readKeyValFile(envPath)
	vpnURL, vpnIP := formatVPNWebURL(vals["NEZIA_VPN_ADDR"])
	domain := strings.TrimSpace(vals["NEZIA_DOMAIN"])
	mtlsAddr := strings.TrimSpace(vals["NEZIA_MTLS_ADDR"])

	probe := ProbeLocalHost(ctx)
	hostIP := ""
	sshPort := 22
	if probe != nil {
		hostIP = probe.PublicIP
		if probe.SSHPort > 0 {
			sshPort = probe.SSHPort
		}
	}
	if sys != nil && sys.SSHPort > 0 {
		sshPort = sys.SSHPort
	}

	var vpnIfaces []string
	for i := range adopted {
		if adopted[i].Protocol != "awg" {
			continue
		}
		if name := awg.IfaceName(adopted[i].ConfigPath); name != "" {
			vpnIfaces = append(vpnIfaces, name)
		}
	}

	p.Step("Control Plane Access")
	if vpnURL != "" {
		extra := " (inside VPN; accept self-signed TLS; add " + vpnIP + " if using client Split Tunneling)"
		if len(vpnIfaces) > 0 {
			extra = " (via " + strings.Join(vpnIfaces, ", ") + "; accept self-signed TLS; add " + vpnIP + " if Split Tunneling is on)"
		}
		p.KV("Web Panel (VPN)", vpnURL+extra)
	}
	if domain != "" {
		p.KV("Web Panel (HTTPS)", "https://"+domain)
	}
	p.KV("SSH Tunnel", formatSSHTunnelCmdFor(hostIP, sshPort, loopback))
	p.KV("Then open", "http://"+loopback)
	if mtlsAddr != "" {
		p.KV("Fleet mTLS", mtlsAddr+" (agents only — not WebUI)")
	}
}
