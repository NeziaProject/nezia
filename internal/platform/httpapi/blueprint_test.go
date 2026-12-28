// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/blueprint"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func TestBlueprintPlanAndIdempotentApply(t *testing.T) {
	t.Parallel()
	srv, st, _ := newTestServer(t)
	ctx := context.Background()

	node := &domain.Node{
		Name: "nl-home", Role: domain.NodeRoleStandalone, Engine: domain.EngineUserspace,
		Status: domain.NodeStatusActive, Endpoint: "203.0.113.5:443",
		AgentTokenHash: "bp-tok-1",
	}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID: node.ID, Name: "awg0", Protocol: domain.ProtocolAWG,
		Engine: domain.EngineUserspace, ListenPort: 443, SubnetPrefix: "10.8.1",
		ClientParams: json.RawMessage(`{"network_role":"vpn"}`),
	}); err != nil {
		t.Fatal(err)
	}

	rawYAML := `
version: 1
scenario: home-gateway
nodes:
  - name: nl-home
    role: standalone
    harden: true
    interfaces:
      - name: awg0
        network_role: home
        stealth_acl: ["198.51.100.10/32"]
    mesh:
      mss_clamping: true
      p2p_ifaces: ["awg-roam"]
      bridges:
        - from_iface: awg-roam
          to_iface: awg0
          dest_cidrs: ["192.0.2.0/24"]
`
	bp, err := blueprint.Parse([]byte(rawYAML))
	if err != nil {
		t.Fatalf("blueprint.Parse: %v", err)
	}
	eng := &blueprint.Engine{Store: st, Fleet: srv.fleet}

	plan1, err := eng.Plan(ctx, bp)
	if err != nil {
		t.Fatalf("Plan 1: %v", err)
	}
	if plan1.Summary.Update < 3 {
		t.Fatalf("expected >= 3 planned updates on clean node, got %+v", plan1.Summary)
	}

	applied, err := eng.Apply(ctx, bp, "admin", "test")
	if err != nil || applied.Failed != 0 || applied.Applied < 3 {
		t.Fatalf("Apply: applied=%d failed=%d err=%v", applied.Applied, applied.Failed, err)
	}

	// Second Plan must be 100% idempotent (0 creates, 0 updates).
	plan2, err := eng.Plan(ctx, bp)
	if err != nil {
		t.Fatalf("Plan 2: %v", err)
	}
	if plan2.Summary.Create != 0 || plan2.Summary.Update != 0 {
		t.Fatalf("expected 0 changes on second Plan, got %+v steps=%+v", plan2.Summary, plan2.Steps)
	}
}
