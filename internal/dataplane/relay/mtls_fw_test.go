// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func TestRenderMTLSFirewallNFT(t *testing.T) {
	t.Parallel()

	doc, count, err := RenderMTLSFirewallNFT(&agentv1.MTLSFirewallPolicy{
		Enabled:    true,
		Port:       8443,
		AllowedIPs: []string{"198.51.100.20", "203.0.113.10", "2001:db8::1"},
	})
	if err != nil {
		t.Fatalf("RenderMTLSFirewallNFT: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 allowed IPs, got %d", count)
	}
	for _, want := range []string{
		"table inet nezia_mtls",
		"priority -100; policy accept;",
		`iifname "lo" tcp dport 8443 meta mark set 0x4e5a4d54 accept`,
		`iifname "awg*" tcp dport 8443 meta mark set 0x4e5a4d54 accept`,
		`iifname "wg*" tcp dport 8443 meta mark set 0x4e5a4d54 accept`,
		"ip saddr { 198.51.100.20, 203.0.113.10 } tcp dport 8443 meta mark set 0x4e5a4d54 accept",
		"ip6 saddr { 2001:db8::1 } tcp dport 8443 meta mark set 0x4e5a4d54 accept",
		"tcp dport 8443 drop",
		"udp dport 8443 drop",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("missing %q in rendered nezia_mtls:\n%s", want, doc)
		}
	}

	if _, _, err := RenderMTLSFirewallNFT(&agentv1.MTLSFirewallPolicy{Enabled: true, Port: 8443, AllowedIPs: []string{"not-an-ip"}}); err == nil {
		t.Fatal("expected error for invalid allowlist IP")
	}
}

func TestMeshMarkAndMultilineDropForwardDetection(t *testing.T) {
	t.Parallel()

	doc, rules, err := RenderMeshNFT(&agentv1.MeshPolicy{
		MSSClamping: true,
		P2PIfaces:   []string{"awg-roam"},
		Bridges:     []agentv1.MeshRule{{FromIface: "awg-roam", ToIface: "awg-home", DestCIDRs: []string{"192.0.2.0/24"}}},
	})
	if err != nil || rules != 3 {
		t.Fatalf("RenderMeshNFT: rules=%d err=%v", rules, err)
	}
	if !strings.Contains(doc, "meta mark set 0x4e5a accept") || !strings.Contains(doc, "maxseg size set rt mtu") {
		t.Fatalf("expected mesh mark 0x4e5a and MSS clamping:\n%s", doc)
	}

	ruleset := `table inet filter {
	chain forward {
		type filter hook forward priority 0;
		policy drop;
	}
}
table ip6 filter {
	chain forward {
		type filter hook forward priority 0; policy drop;
	}
}`
	chains := findDropForwardChains(ruleset)
	if len(chains) != 1 || chains[0].family != "inet" || chains[0].table != "filter" {
		t.Fatalf("expected only inet/ip drop forward chain (ignoring ip6), got %+v", chains)
	}
}
