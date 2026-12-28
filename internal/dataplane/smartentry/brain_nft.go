// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	brainNFTPath   = "/etc/nftables.d/nezia-brain.nft"
	brainForwardMk = "0x4e5a" // Shared forward-allow mark with nezia_mesh (H-08)
	brainRouteMk   = "0x10"   // Matches ip rule fwmark 0x10 -> table 100 (F-04)
)

var (
	reIfaceName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)
	reBrainMark = regexp.MustCompile(`^(0x[0-9a-fA-F]{1,8}|[1-9]\d{0,9})$`)
)

// BrainNFTConfig configures `table inet brain` for Mode B Smart Entry (F-05).
type BrainNFTConfig struct {
	ClientIfaces []string
	UplinkIfaces []string
	WANInterface string
	DNSPort      int  // Default 5353 (avoids systemd-resolved :53 conflict)
	BlockDoT     bool // Reject TCP/UDP 853 from client_ifaces to prevent DNS bypass
	FWMark       string
}

// RenderBrainBaseNFT renders the idempotent `table inet brain` base structure WITHOUT deleting
// the live `@vpn_dst` dynamic set, so active client streams survive list refreshes and reconciles.
func RenderBrainBaseNFT(cfg *BrainNFTConfig) (string, error) {
	if cfg == nil {
		return "", errors.New("brain nft config is required")
	}
	clients, err := sanitizeIfaces(cfg.ClientIfaces)
	if err != nil || len(clients) == 0 {
		return "", errors.New("brain nft requires at least one valid client interface")
	}
	uplinks, err := sanitizeIfaces(cfg.UplinkIfaces)
	if err != nil {
		return "", err
	}
	dnsPort := cfg.DNSPort
	if dnsPort <= 0 || dnsPort > 65535 {
		dnsPort = 5353
	}
	mark := strings.TrimSpace(cfg.FWMark)
	if mark == "" {
		mark = brainRouteMk
	} else if v, pErr := strconv.ParseUint(mark, 0, 32); !reBrainMark.MatchString(mark) || pErr != nil || v == 0 {
		return "", fmt.Errorf("invalid brain fwmark %q", cfg.FWMark)
	}
	wan := strings.TrimSpace(cfg.WANInterface)
	if wan != "" && !reIfaceName.MatchString(wan) {
		return "", fmt.Errorf("invalid WAN interface %q", wan)
	}

	clientSet := quoteList(clients)
	var b strings.Builder
	// Idempotent creation: never deletes table inet brain so live @vpn_dst elements stay intact!
	b.WriteString("table inet brain {\n")
	b.WriteString("\tset vpn_cidr {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\tauto-merge\n\t}\n")
	b.WriteString("\tset bypass_cidr {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\tauto-merge\n\t}\n")
	b.WriteString("\tset vpn_dst {\n\t\ttype ipv4_addr\n\t\tflags dynamic, timeout\n\t\ttimeout 2h\n\t}\n")

	b.WriteString("\tchain prerouting_dns {\n\t\ttype nat hook prerouting priority dstnat; policy accept;\n\t}\n")
	b.WriteString("\tchain prerouting_mark {\n\t\ttype filter hook prerouting priority mangle; policy accept;\n\t}\n")
	b.WriteString("\tchain input_dns {\n\t\ttype filter hook input priority -10; policy accept;\n\t}\n")
	b.WriteString("\tchain forward_mark {\n\t\ttype filter hook forward priority -5; policy accept;\n\t}\n")
	b.WriteString("\tchain postrouting_nat {\n\t\ttype nat hook postrouting priority srcnat; policy accept;\n\t}\n")
	b.WriteString("}\n")

	// Flush ONLY chains (never @vpn_dst!) and repopulate rules atomically.
	for _, ch := range []string{"prerouting_dns", "prerouting_mark", "input_dns", "forward_mark", "postrouting_nat"} {
		fmt.Fprintf(&b, "flush chain inet brain %s\n", ch)
	}

	// Transparent IPv4 DNS capture :53 -> embedded Go DNS :5353 (meta nfproto ipv4 avoids blackholing IPv6 DNS, M-22).
	fmt.Fprintf(&b, "add rule inet brain prerouting_dns iifname { %s } meta nfproto ipv4 udp dport 53 redirect to :%d\n", clientSet, dnsPort)
	fmt.Fprintf(&b, "add rule inet brain prerouting_dns iifname { %s } meta nfproto ipv4 tcp dport 53 redirect to :%d\n", clientSet, dnsPort)

	// Mark matched VPN traffic with fwmark 0x10 (bypass_cidr always wins over vpn sets).
	fmt.Fprintf(&b, "add rule inet brain prerouting_mark iifname { %s } ip daddr @bypass_cidr return\n", clientSet)
	fmt.Fprintf(&b, "add rule inet brain prerouting_mark iifname { %s } ip daddr @vpn_cidr meta mark set %s\n", clientSet, mark)
	fmt.Fprintf(&b, "add rule inet brain prerouting_mark iifname { %s } ip daddr @vpn_dst meta mark set %s\n", clientSet, mark)

	// Allow redirected DNS strictly from loopback & client_ifaces, and drop WAN/foreign traffic to dnsPort (P1-3).
	fmt.Fprintf(&b, "add rule inet brain input_dns iifname \"lo\" udp dport %d accept\n", dnsPort)
	fmt.Fprintf(&b, "add rule inet brain input_dns iifname \"lo\" tcp dport %d accept\n", dnsPort)
	fmt.Fprintf(&b, "add rule inet brain input_dns iifname { %s } udp dport %d accept\n", clientSet, dnsPort)
	fmt.Fprintf(&b, "add rule inet brain input_dns iifname { %s } tcp dport %d accept\n", clientSet, dnsPort)
	fmt.Fprintf(&b, "add rule inet brain input_dns udp dport %d drop\n", dnsPort)
	fmt.Fprintf(&b, "add rule inet brain input_dns tcp dport %d drop\n", dnsPort)
	if cfg.BlockDoT {
		fmt.Fprintf(&b, "add rule inet brain input_dns iifname { %s } tcp dport 853 reject with tcp reset\n", clientSet)
		fmt.Fprintf(&b, "add rule inet brain input_dns iifname { %s } udp dport 853 drop\n", clientSet)
		fmt.Fprintf(&b, "add rule inet brain forward_mark iifname { %s } tcp dport 853 reject with tcp reset\n", clientSet)
		fmt.Fprintf(&b, "add rule inet brain forward_mark iifname { %s } udp dport 853 drop\n", clientSet)
	}

	// MSS clamping BEFORE accept (H-11) + Forward mark 0x4e5a (compatible with policy drop forward chains).
	b.WriteString("add rule inet brain forward_mark tcp flags syn tcp option maxseg size set rt mtu\n")
	fmt.Fprintf(&b, "add rule inet brain forward_mark iifname { %s } meta mark set %s accept\n", clientSet, brainForwardMk)
	fmt.Fprintf(&b, "add rule inet brain forward_mark oifname { %s } ct state established,related meta mark set %s accept\n", clientSet, brainForwardMk)

	// NAT masquerade for both Exit uplinks and direct RU WAN.
	if len(uplinks) > 0 {
		fmt.Fprintf(&b, "add rule inet brain postrouting_nat oifname { %s } masquerade\n", quoteList(uplinks))
	}
	if wan != "" {
		fmt.Fprintf(&b, "add rule inet brain postrouting_nat iifname { %s } oifname %q masquerade\n", clientSet, wan)
	}
	return b.String(), nil
}

// RenderCIDRSetUpdate builds a non-destructive nft script that atomically replaces
// `@vpn_cidr` and `@bypass_cidr` while leaving live `@vpn_dst` entries completely untouched.
func RenderCIDRSetUpdate(vpnCIDRs, bypassCIDRs []string) string {
	var b strings.Builder
	b.WriteString("flush set inet brain vpn_cidr\n")
	writeChunkedSetAdd(&b, "vpn_cidr", vpnCIDRs)
	b.WriteString("flush set inet brain bypass_cidr\n")
	writeChunkedSetAdd(&b, "bypass_cidr", bypassCIDRs)
	return b.String()
}

// ApplyBrainNFT applies both base rules and CIDR sets atomically and persists /etc/nftables.d/nezia-brain.nft.
// On legacy hosts whose `table inet brain` lacks `flags dynamic` on `vpn_dst`, it snapshots live IPs,
// recreates the table atomically, and restores them without losing active VPN streams (P0-6).
func ApplyBrainNFT(ctx context.Context, cfg *BrainNFTConfig, vpnCIDRs, bypassCIDRs []string, log *slog.Logger) error {
	baseDoc, err := RenderBrainBaseNFT(cfg)
	if err != nil {
		return err
	}
	dnsPort := cfg.DNSPort
	if dnsPort <= 0 || dnsPort > 65535 {
		dnsPort = 5353
	}
	if compatErr := ensureBrainExternalCompatibility(ctx, dnsPort, log); compatErr != nil {
		return compatErr
	}

	cidrDoc := RenderCIDRSetUpdate(vpnCIDRs, bypassCIDRs)
	persistDoc := baseDoc + cidrDoc
	applyDoc := persistDoc
	if recreate, savedIPs := needsLegacyBrainMigration(ctx); recreate {
		if log != nil {
			log.Info("migrating legacy table inet brain to flags dynamic, timeout", "preserved_ips", len(savedIPs))
		}
		applyDoc = "delete table inet brain\n" + persistDoc + RenderVPNDstRestore(savedIPs, 7200)
	}
	if err := execNFTScriptWithTimeout(ctx, applyDoc, 15*time.Second); err != nil {
		if log != nil {
			log.Warn("table inet brain nft apply failed", "error", err)
		}
		return err
	}
	if os.MkdirAll(filepath.Dir(brainNFTPath), 0o750) == nil {
		_ = os.WriteFile(brainNFTPath, []byte(persistDoc), 0o644)
	}
	// Safe Adoption: disable legacy smartdns.service ONLY after native Go DNS & table inet brain succeed.
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "smartdns").Run() == nil {
		_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", "smartdns").Run()
	}
	return nil
}

// DeleteBrainNFT removes `table inet brain` and its boot persistence file when Smart Entry is disabled.
func DeleteBrainNFT(ctx context.Context) {
	_ = exec.CommandContext(ctx, "nft", "delete", "table", "inet", "brain").Run()
	_ = os.Remove(brainNFTPath)
}

func writeChunkedSetAdd(b *strings.Builder, setName string, cidrs []string) {
	const chunkSize = 256
	for i := 0; i < len(cidrs); i += chunkSize {
		end := min(i+chunkSize, len(cidrs))
		fmt.Fprintf(b, "add element inet brain %s { %s }\n", setName, strings.Join(cidrs[i:end], ", "))
	}
}

func sanitizeIfaces(in []string) ([]string, error) {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !reIfaceName.MatchString(s) {
			return nil, fmt.Errorf("invalid interface name %q", raw)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = `"` + s + `"`
	}
	return strings.Join(quoted, ", ")
}

func detectDefaultWAN(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "ip", "-4", "route", "show", "default").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "dev" && reIfaceName.MatchString(fields[i+1]) {
			return fields[i+1]
		}
	}
	return ""
}
