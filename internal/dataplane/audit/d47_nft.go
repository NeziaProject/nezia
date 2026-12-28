// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	d47NFTPath         = "/etc/nftables.d/nezia-d47.nft"
	inputNFTPath       = "/etc/nftables.d/nezia-input.nft"
	nftRestoreUnitPath = "/etc/systemd/system/nezia-nftables.service"
	journaldDropInPath = "/etc/systemd/journald.conf.d/99-nezia.conf"
	d47SysctlPath      = "/etc/sysctl.d/99-nezia-d47.conf"
	mtlsAllowMark      = "0x4e5a4d54"
)

// D47Options tunes baseline host hardening and optional default-deny input firewall (H-05, N-2).
type D47Options struct {
	DockerSafe         bool
	PublicDomain       string
	ExtraUDPPorts      []int
	ExtraTCPPorts      []int
	PortACLs           []agentv1.PortACL
	UntrustedVPNIfaces []string
	HasMTLS            bool
}

// InputFirewallConfig holds the validated ports allowed through table inet nezia_input.
type InputFirewallConfig struct {
	SSHPorts           []int
	UDPPorts           []int
	TCPPorts           []int
	PortACLs           []agentv1.PortACL
	UntrustedVPNIfaces []string
	WANInterface       string
	AllowHTTP          bool
	HasMTLS            bool
}

var d47SysctlBaseline = []string{
	"net.core.default_qdisc=fq",
	"net.ipv4.tcp_congestion_control=bbr",
	"net.ipv4.ip_forward=1",
	"net.ipv4.tcp_syncookies=1",
	"net.ipv4.conf.all.accept_redirects=0",
	"net.ipv4.conf.default.accept_redirects=0",
	"net.ipv4.conf.all.send_redirects=0",
	"net.ipv4.conf.all.accept_source_route=0",
	"vm.swappiness=10",
}

// RenderD47NFT returns the persistent CVE-2026-98432 nftables table covering both input and forward hooks.
func RenderD47NFT() string {
	return "table inet nezia_d47\ndelete table inet nezia_d47\ntable inet nezia_d47 {\n" +
		"\tchain input {\n\t\ttype filter hook input priority -150; policy accept;\n" +
		"\t\tip hdrlength != 5 drop\n\t}\n" +
		"\tchain forward {\n\t\ttype filter hook forward priority -150; policy accept;\n" +
		"\t\tip hdrlength != 5 drop\n\t}\n}\n"
}

// RenderDefaultDenyInputNFT renders a fail-closed default-deny input table for non-Docker VDS hosts.
// It refuses to render unless at least one active SSH port is present (prevents self-lockout).
func RenderDefaultDenyInputNFT(cfg *InputFirewallConfig) (string, error) {
	if cfg == nil {
		return "", errors.New("input firewall config is required")
	}
	sshPorts := uniqueValidPorts(cfg.SSHPorts)
	if len(sshPorts) == 0 {
		return "", errors.New("refusing default-deny input firewall without at least one verified SSH port")
	}
	udpPorts := uniqueValidPorts(cfg.UDPPorts)
	tcpPorts := append([]int(nil), cfg.TCPPorts...)
	if cfg.AllowHTTP {
		tcpPorts = append(tcpPorts, 80, 443)
	}
	tcpPorts = uniqueValidPorts(tcpPorts)
	udpPorts, tcpPorts, aclRules, aclErr := filterAndPreparePortACLs(sshPorts, udpPorts, tcpPorts, cfg.PortACLs)
	if aclErr != nil {
		return "", aclErr
	}

	var b strings.Builder
	b.WriteString("table inet nezia_input\ndelete table inet nezia_input\ntable inet nezia_input {\n")
	b.WriteString("\tchain input {\n\t\ttype filter hook input priority 0; policy drop;\n")
	b.WriteString("\t\tiifname \"lo\" accept\n")
	b.WriteString("\t\tct state established,related accept\n")
	b.WriteString("\t\tct state invalid drop\n")
	b.WriteString("\t\tip protocol icmp icmp type { echo-request, destination-unreachable, time-exceeded, parameter-problem } accept\n")
	b.WriteString("\t\tip6 nexthdr icmpv6 icmpv6 type { echo-request, destination-unreachable, packet-too-big, time-exceeded, parameter-problem, nd-router-advert, nd-neighbor-solicit, nd-neighbor-advert } accept\n")
	if untrusted := sanitizeNFTIfaces(cfg.UntrustedVPNIfaces); len(untrusted) > 0 {
		// H-09: drop untrusted/backbone VPN interfaces BEFORE mTLS allow-mark and blanket awg* accept.
		fmt.Fprintf(&b, "\t\tiifname { %s } drop\n", quoteNFTList(untrusted))
	}
	if cfg.HasMTLS {
		fmt.Fprintf(&b, "\t\tmeta mark %s accept\n", mtlsAllowMark)
	}
	b.WriteString("\t\tiifname \"awg*\" accept\n")
	b.WriteString("\t\tiifname \"wg*\" accept\n")
	fmt.Fprintf(&b, "\t\ttcp dport { %s } accept\n", joinIntPorts(sshPorts))
	if len(udpPorts) > 0 {
		fmt.Fprintf(&b, "\t\tudp dport { %s } accept\n", joinIntPorts(udpPorts))
	}
	if len(tcpPorts) > 0 {
		fmt.Fprintf(&b, "\t\ttcp dport { %s } accept\n", joinIntPorts(tcpPorts))
	}
	for _, rule := range aclRules {
		b.WriteString(rule)
	}
	b.WriteString("\t}\n")
	b.WriteString("\tchain forward {\n\t\ttype filter hook forward priority 0; policy drop;\n")
	b.WriteString("\t\tct state established,related accept\n")
	b.WriteString("\t\tct state invalid drop\n")
	b.WriteString("\t\tmeta mark 0x4e5a accept\n")
	if wan := sanitizeNFTIface(cfg.WANInterface); wan != "" {
		fmt.Fprintf(&b, "\t\tiifname \"awg*\" oifname %q accept\n", wan)
		fmt.Fprintf(&b, "\t\tiifname \"wg*\" oifname %q accept\n", wan)
	}
	b.WriteString("\t}\n}\n")
	return b.String(), nil
}

func applyD47SysctlAndJournald(ctx context.Context) []string {
	var applied []string
	for _, kv := range d47SysctlBaseline {
		if err := exec.CommandContext(ctx, "sysctl", "-w", kv).Run(); err == nil { //nolint:gosec // fixed sysctl constants
			applied = append(applied, kv)
		}
	}
	if os.MkdirAll(filepath.Dir(d47SysctlPath), 0o750) == nil {
		_ = os.WriteFile(d47SysctlPath, []byte(strings.Join(d47SysctlBaseline, "\n")+"\n"), 0o644)
	}
	if ensureJournaldLimit(ctx) {
		applied = append(applied, "journald:200M")
	}
	return applied
}

func ensureJournaldLimit(ctx context.Context) bool {
	const body = "[Journal]\nSystemMaxUse=200M\n"
	if cur, err := os.ReadFile(journaldDropInPath); err == nil && string(cur) == body {
		return true
	}
	if err := os.MkdirAll(filepath.Dir(journaldDropInPath), 0o750); err != nil {
		return false
	}
	if err := os.WriteFile(journaldDropInPath, []byte(body), 0o644); err != nil {
		return false
	}
	_ = exec.CommandContext(ctx, "systemctl", "restart", "systemd-journald").Run()
	return true
}

func persistNFTAndBootRestore(ctx context.Context, path, doc string) {
	if os.MkdirAll(filepath.Dir(path), 0o750) == nil {
		_ = os.WriteFile(path, []byte(doc), 0o644)
	}
	const unit = `[Unit]
Description=Nezia Persistent nftables Baseline Restore
After=nftables.service
Before=network-online.target nezia-agent.service
Wants=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -c 'set -e; for f in /etc/nftables.d/nezia-*.nft; do [ -f "$f" ] && /usr/sbin/nft -f "$f"; done'

[Install]
WantedBy=multi-user.target
`
	if cur, err := os.ReadFile(nftRestoreUnitPath); err != nil || string(cur) != unit {
		if os.WriteFile(nftRestoreUnitPath, []byte(unit), 0o644) == nil {
			_ = exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
			_ = exec.CommandContext(ctx, "systemctl", "enable", "nezia-nftables.service").Run()
		}
	}
}

// collectLocalVPNPorts scans host AWG/WG configs so readonly interfaces are never locked out by default-deny.
func collectLocalVPNPorts() []int {
	var ports []int
	for _, pat := range []string{"/etc/amnezia/amneziawg/*.conf", "/etc/wireguard/*.conf"} {
		matches, _ := filepath.Glob(pat)
		for _, p := range matches {
			raw, err := os.ReadFile(p) //nolint:gosec // scans fixed WireGuard/AWG config dirs only
			if err != nil {
				continue
			}
			for line := range strings.SplitSeq(string(raw), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(strings.ToLower(t), "[peer]") {
					break
				}
				k, v, ok := strings.Cut(t, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "ListenPort") {
					continue
				}
				if n, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr == nil && n > 0 && n <= 65535 {
					ports = append(ports, n)
				}
			}
		}
	}
	return uniqueValidPorts(ports)
}

func uniqueValidPorts(in []int) []int {
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, p := range in {
		if p >= 1 && p <= 65535 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out
}

func joinIntPorts(ports []int) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ", ")
}
