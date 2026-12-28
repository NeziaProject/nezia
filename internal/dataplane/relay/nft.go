// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package relay reconciles declarative Mode A L4 nftables DNAT + Masquerade rules
// and collects live byte/packet counters via `nft -j` (ADR-0010).
package relay

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	// TableName is the isolated nftables table owned exclusively by Nezia.
	TableName      = "nezia_relay"
	forwardComment = "nezia-relay-managed"
	relayNFTPath   = "/etc/nftables.d/nezia-relay.nft"
)

// Runner abstracts external command execution for hermetic unit testing.
type Runner interface {
	Run(ctx context.Context, stdin, name string, args ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, stdin, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // commands and validated inputs are controlled internally
	if stdin != "" {
		cmd.Stdin = bytes.NewBufferString(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w (%s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// ValidateRule verifies that a RelayRule has safe, routable parameters before nft interpolation.
func ValidateRule(r agentv1.RelayRule) error {
	if r.ID <= 0 {
		return fmt.Errorf("relay rule id must be > 0, got %d", r.ID)
	}
	if r.Protocol != "udp" && r.Protocol != "tcp" {
		return fmt.Errorf("relay %d: protocol must be udp or tcp, got %q", r.ID, r.Protocol)
	}
	if r.ListenPort < 1 || r.ListenPort > 65535 {
		return fmt.Errorf("relay %d: invalid listen_port %d", r.ID, r.ListenPort)
	}
	if r.TargetPort < 1 || r.TargetPort > 65535 {
		return fmt.Errorf("relay %d: invalid target_port %d", r.ID, r.TargetPort)
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(r.TargetHost))
	if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLoopback() {
		return fmt.Errorf("relay %d: target_host must be a routable IPv4 literal, got %q", r.ID, r.TargetHost)
	}
	return nil
}

// BuildNFTDocument renders an atomic, idempotent nftables document for all managed relays.
// Byte/packet counters live in `chain forward` (filter hook) so every packet is counted rather
// than only the first conntrack packet in `type nat` chains (H-10).
func BuildNFTDocument(rules []agentv1.RelayRule) (string, error) {
	seen := make(map[string]struct{}, len(rules))
	var pre, post, fwd strings.Builder
	for _, r := range rules {
		if err := ValidateRule(r); err != nil {
			return "", err
		}
		key := r.Protocol + ":" + strconv.Itoa(r.ListenPort)
		if _, dup := seen[key]; dup {
			return "", fmt.Errorf("duplicate relay listener %s", key)
		}
		seen[key] = struct{}{}
		host := strings.TrimSpace(r.TargetHost)
		fmt.Fprintf(&pre,
			"\t\tfib daddr type local %s dport %d dnat to %s:%d\n",
			r.Protocol, r.ListenPort, host, r.TargetPort)
		fmt.Fprintf(&post,
			"\t\tct status dnat ct original proto-dst %d ip daddr %s %s dport %d masquerade\n",
			r.ListenPort, host, r.Protocol, r.TargetPort)
		fmt.Fprintf(&fwd,
			"\t\tct status dnat ct original proto-dst %d ip daddr %s %s dport %d counter meta mark set 0x4e5a comment \"nezia-relay-in-%d\"\n",
			r.ListenPort, host, r.Protocol, r.TargetPort, r.ID)
		fmt.Fprintf(&fwd,
			"\t\tct status dnat ct original proto-dst %d ip saddr %s %s sport %d counter meta mark set 0x4e5a comment \"nezia-relay-out-%d\"\n",
			r.ListenPort, host, r.Protocol, r.TargetPort, r.ID)
	}

	var doc strings.Builder
	fmt.Fprintf(&doc, "table ip %s\ndelete table ip %s\ntable ip %s {\n", TableName, TableName, TableName)
	doc.WriteString("\tchain prerouting {\n\t\ttype nat hook prerouting priority -101; policy accept;\n")
	doc.WriteString(pre.String())
	doc.WriteString("\t}\n\tchain forward {\n\t\ttype filter hook forward priority -5; policy accept;\n")
	doc.WriteString(fwd.String())
	doc.WriteString("\t}\n\tchain postrouting {\n\t\ttype nat hook postrouting priority 99; policy accept;\n")
	doc.WriteString(post.String())
	doc.WriteString("\t}\n}\n")
	return doc.String(), nil
}

// Sync reconciles the host nftables relay table using system binaries.
func Sync(ctx context.Context, rules []agentv1.RelayRule, draining bool, log *slog.Logger) (int, error) {
	return SyncWith(ctx, execRunner{}, rules, draining, log)
}

// SyncWith reconciles `table ip nezia_relay` and forward-drop hooks (ADR-0010 Guardrail #1).
func SyncWith(ctx context.Context, run Runner, rules []agentv1.RelayRule, draining bool, log *slog.Logger) (int, error) {
	if draining || len(rules) == 0 {
		_, _ = run.Run(ctx, "", "nft", "delete", "table", "ip", TableName)
		removeForwardHooks(ctx, run)
		if _, ok := run.(execRunner); ok {
			_ = os.Remove(relayNFTPath)
		}
		return 0, nil
	}
	doc, err := BuildNFTDocument(rules)
	if err != nil {
		return 0, err
	}
	if _, err := run.Run(ctx, "", "sysctl", "-w", "net.ipv4.ip_forward=1"); err != nil {
		return 0, fmt.Errorf("enable ipv4 forwarding: %w", err)
	}
	// Preserve live nftables counters when the rendered table matches disk and is already loaded (H-10).
	skipTableRecreate := false
	if _, ok := run.(execRunner); ok {
		if prev, rErr := os.ReadFile(relayNFTPath); rErr == nil && string(prev) == doc {
			if _, lErr := run.Run(ctx, "", "nft", "list", "table", "ip", TableName); lErr == nil {
				skipTableRecreate = true
			}
		}
	}
	if !skipTableRecreate {
		if _, err := run.Run(ctx, doc, "nft", "-f", "-"); err != nil {
			return 0, fmt.Errorf("apply nftables relay table: %w", err)
		}
	}
	if _, ok := run.(execRunner); ok {
		if os.MkdirAll(filepath.Dir(relayNFTPath), 0o750) == nil {
			_ = os.WriteFile(relayNFTPath, []byte(doc), 0o644)
		}
		if os.MkdirAll("/etc/sysctl.d", 0o750) == nil {
			_ = os.WriteFile("/etc/sysctl.d/99-nezia-forward.conf", []byte("net.ipv4.ip_forward=1\n"), 0o644)
		}
	}
	applyForwardHooks(ctx, run, rules, log)
	if log != nil {
		log.Info("nftables relays reconciled", "table", TableName, "rules", len(rules))
	}
	return len(rules), nil
}
