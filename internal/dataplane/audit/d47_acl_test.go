// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func TestRenderDefaultDenyInputNFTWithPortACLs(t *testing.T) {
	t.Parallel()

	doc, err := RenderDefaultDenyInputNFT(&InputFirewallConfig{
		SSHPorts: []int{2222},
		UDPPorts: []int{443, 51820, 41111},
		TCPPorts: []int{8444, 2222},
		PortACLs: []agentv1.PortACL{
			{
				Protocol:       "udp",
				Port:           51820,
				InterfaceName:  "awg-exit",
				AllowedSources: []string{"198.51.100.10", "203.0.113.0/24", "2001:db8::1"},
			},
			{
				// Anti-lockout: SSH port must never be scoped by PortACL.
				Protocol:       "tcp",
				Port:           2222,
				InterfaceName:  "bad-ssh",
				AllowedSources: []string{"192.0.2.1/32"},
			},
		},
		HasMTLS: true,
	})
	if err != nil {
		t.Fatalf("RenderDefaultDenyInputNFT: %v", err)
	}
	// Public UDP set must NOT contain 51820 (scoped by ACL), only 443 and 41111.
	if !strings.Contains(doc, "udp dport { 443, 41111 } accept") {
		t.Fatalf("expected public UDP ports without 51820, got:\n%s", doc)
	}
	if !strings.Contains(doc, `ip saddr { 198.51.100.10/32, 203.0.113.0/24 } udp dport 51820 accept comment "nezia-acl:awg-exit"`) {
		t.Fatalf("missing IPv4 scoped ACL rule, got:\n%s", doc)
	}
	if !strings.Contains(doc, `ip6 saddr { 2001:db8::1/128 } udp dport 51820 accept comment "nezia-acl:awg-exit"`) {
		t.Fatalf("missing IPv6 scoped ACL rule, got:\n%s", doc)
	}
	if strings.Contains(doc, "nezia-acl:bad-ssh") {
		t.Fatalf("SSH port must never receive a PortACL rule, got:\n%s", doc)
	}
	if !strings.Contains(doc, "meta mark 0x4e5a4d54 accept") {
		t.Fatalf("missing mTLS allow mark rule, got:\n%s", doc)
	}
}

func TestRenderDefaultDenyInputNFTRejectsInvalidPortACL(t *testing.T) {
	t.Parallel()

	_, err := RenderDefaultDenyInputNFT(&InputFirewallConfig{
		SSHPorts: []int{22},
		UDPPorts: []int{51820},
		PortACLs: []agentv1.PortACL{
			{Protocol: "udp", Port: 51820, AllowedSources: []string{"not-an-ip"}},
		},
	})
	if err == nil {
		t.Fatal("expected error for invalid PortACL source CIDR")
	}
}

func TestRenderDefaultDenyInputNFTForwardDropAndUntrustedIfaces(t *testing.T) {
	t.Parallel()

	doc, err := RenderDefaultDenyInputNFT(&InputFirewallConfig{
		SSHPorts:           []int{5559},
		UDPPorts:           []int{443},
		UntrustedVPNIfaces: []string{"awg-ru-bak", "awg-nl", "bad;iface"},
		WANInterface:       "ens3",
		HasMTLS:            true,
	})
	if err != nil {
		t.Fatalf("RenderDefaultDenyInputNFT: %v", err)
	}
	dropIdx := strings.Index(doc, `iifname { "awg-nl", "awg-ru-bak" } drop`)
	allowIdx := strings.Index(doc, `iifname "awg*" accept`)
	mtlsIdx := strings.Index(doc, "meta mark 0x4e5a4d54 accept")
	if dropIdx == -1 || allowIdx == -1 || mtlsIdx == -1 {
		t.Fatalf("missing expected input isolation rules:\n%s", doc)
	}
	// H-09: UntrustedVPNIfaces drop MUST come before mTLS mark accept and blanket awg* accept.
	if dropIdx >= mtlsIdx || mtlsIdx >= allowIdx {
		t.Fatalf("expected order untrusted-drop < mTLS < blanket-awg-accept:\n%s", doc)
	}
	if strings.Contains(doc, "bad;iface") {
		t.Fatalf("invalid iface name must be stripped:\n%s", doc)
	}
	for _, want := range []string{
		"chain forward {",
		"type filter hook forward priority 0; policy drop;",
		"meta mark 0x4e5a accept",
		`iifname "awg*" oifname "ens3" accept`,
		`iifname "wg*" oifname "ens3" accept`,
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("missing forward isolation rule %q:\n%s", want, doc)
		}
	}
}
