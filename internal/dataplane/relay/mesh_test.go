// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func TestRenderMeshNFTValidRoamAndHomeLAN(t *testing.T) {
	t.Parallel()
	doc, rules, err := RenderMeshNFT(&agentv1.MeshPolicy{
		MSSClamping: true,
		P2PIfaces:   []string{"awg-roam"},
		Bridges: []agentv1.MeshRule{{
			FromIface: "awg-roam",
			ToIface:   "awg-home",
			DestCIDRs: []string{"192.168.1.0/24"},
		}},
	})
	if err != nil {
		t.Fatalf("RenderMeshNFT failed: %v", err)
	}
	if rules != 3 {
		t.Fatalf("ruleCount = %d, want 3", rules)
	}
	for _, want := range []string{
		"table inet nezia_mesh",
		`iifname "awg-roam" oifname "awg-roam" meta mark set 0x4e5a accept`,
		`iifname "awg-roam" oifname "awg-home" ip daddr { 192.168.1.0/24 } meta mark set 0x4e5a accept`,
		`iifname "awg-home" oifname "awg-roam" ct state established,related meta mark set 0x4e5a accept`,
		"tcp flags syn tcp option maxseg size set rt mtu",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("nft doc missing %q:\n%s", want, doc)
		}
	}
}

func TestRenderMeshNFTRejectsInjection(t *testing.T) {
	t.Parallel()
	if _, _, err := RenderMeshNFT(&agentv1.MeshPolicy{
		P2PIfaces: []string{`awg0"; drop`},
	}); err == nil {
		t.Fatal("expected error for invalid interface name")
	}
	if _, _, err := RenderMeshNFT(&agentv1.MeshPolicy{
		Bridges: []agentv1.MeshRule{{
			FromIface: "awg-roam",
			ToIface:   "awg-home",
			DestCIDRs: []string{"not-a-cidr"},
		}},
	}); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}
