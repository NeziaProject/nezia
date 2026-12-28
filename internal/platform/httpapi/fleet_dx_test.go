// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

func TestFleetDoctorAndOneStepLinks(t *testing.T) {
	t.Parallel()
	srv, st, _ := newTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()

	entry := &domain.Node{
		Name: "ru-entry-1", Role: domain.NodeRoleEntry, Engine: domain.EngineKernel,
		Status: domain.NodeStatusActive, Endpoint: "198.51.100.10:443",
		AgentVersion: "v1.12.0", AgentTokenHash: "tok-hash-entry-1", LastSeenAt: &now,
	}
	exit := &domain.Node{
		Name: "nl-home", Role: domain.NodeRoleStandalone, Engine: domain.EngineUserspace,
		Status: domain.NodeStatusActive, Endpoint: "203.0.113.5:443",
		AgentVersion: "v1.12.0", AgentTokenHash: "tok-hash-exit-1", LastSeenAt: &now,
	}
	if err := st.CreateNode(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNode(ctx, exit); err != nil {
		t.Fatal(err)
	}

	// Seed an isolated infra interface on nl-home so 1-step link connects directly + enables Stealth ACL.
	iface := &domain.NodeInterface{
		NodeID:       exit.ID,
		Name:         "awg-ru-bak",
		Protocol:     domain.ProtocolAWG,
		Engine:       domain.EngineUserspace,
		ListenPort:   55672,
		SubnetPrefix: "10.9.91",
		ServerPubKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		ClientParams: json.RawMessage(`{"network_role":"infra","Jc":"6","Jmin":"20","Jmax":"200","S1":"24","S2":"24","S3":"24","S4":"24","H1":"1","H2":"2","H3":"3","H4":"4"}`),
	}
	if err := st.UpsertNodeInterface(ctx, iface); err != nil {
		t.Fatal(err)
	}

	// 1. One-step backup-exit link by node names -> links & auto-populates Stealth ACL on infra iface.
	linkRes, err := srv.fleet.CreateFleetLink(ctx, &fleet.LinkInput{
		FromNode: "ru-entry-1",
		ToNode:   "nl-home",
		Role:     "backup-exit",
		Preset:   "dtls",
	})
	if err != nil {
		t.Fatalf("CreateFleetLink(backup-exit): %v", err)
	}
	if linkRes.Status != "linked" || linkRes.TargetIface != "awg-ru-bak" || !linkRes.ExitACLAutoUpdated {
		t.Fatalf("unexpected backup-exit link result: %+v", linkRes)
	}

	// 2. Mesh link configures nezia_mesh bridge + MSS clamping idempotently.
	meshRes, err := srv.fleet.CreateFleetLink(ctx, &fleet.LinkInput{
		FromNode:  "nl-home",
		ToNode:    "nl-home",
		Role:      "mesh",
		FromIface: "awg-roam",
		ToIface:   "awg0",
		DestCIDRs: []string{"192.0.2.0/24"},
	})
	if err != nil {
		t.Fatalf("CreateFleetLink(mesh): %v", err)
	}
	if meshRes.Status != "mesh_configured" {
		t.Fatalf("unexpected mesh link result: %+v", meshRes)
	}

	// 3. Unified 6-stage Fleet Doctor inspects both nodes cleanly.
	doc, err := srv.fleet.RunFleetDoctor(ctx, "v1.12.0")
	if err != nil {
		t.Fatalf("RunFleetDoctor: %v", err)
	}
	if len(doc.Nodes) != 2 {
		t.Fatalf("expected 2 nodes in fleet doctor, got %d", len(doc.Nodes))
	}
	if doc.Summary.Pass == 0 {
		t.Fatalf("expected at least some passing checks, got %+v", doc.Summary)
	}
	_ = http.StatusOK
}
