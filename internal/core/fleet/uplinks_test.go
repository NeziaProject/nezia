// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/plugins"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestZeroTrustLinkExitAutoUpdatesStealthACLAndRegistersExitPeer(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	bus := plugins.NewBus()
	events, unsub := bus.Subscribe(16)
	defer unsub()
	svc := &fleet.Service{Store: db, Bus: bus}

	// Seed admin user so infra peer has an owner.
	if err = db.CreateUser(ctx, &domain.User{Username: "admin", FirstName: "Admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	entry := &domain.Node{Name: "ru-entry-1", Role: domain.NodeRoleEntry, Status: domain.NodeStatusActive, Endpoint: "198.51.100.10:443", AgentTokenHash: "h-entry"}
	exit := &domain.Node{Name: "nl-exit-1", Role: domain.NodeRoleExit, Status: domain.NodeStatusActive, Endpoint: "203.0.113.20:51820", AgentTokenHash: "h-exit"}
	if err = db.CreateNode(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateNode(ctx, exit); err != nil {
		t.Fatal(err)
	}
	if err = db.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID:         exit.ID,
		Name:           "awg0",
		Protocol:       domain.ProtocolAWG,
		Engine:         domain.EngineKernel,
		ListenPort:     51820,
		SubnetPrefix:   "10.8.1",
		ServerPubKey:   "exitServerPubKey==",
		AllowedSources: []string{"192.0.2.5/32"}, // Active Stealth ACL!
		IsPrimary:      true,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 1-click LinkExitNode: must NOT store private keys and MUST auto-add Entry IP to Exit Stealth ACL.
	res, err := svc.LinkExitNode(ctx, &fleet.LinkExitInput{
		EntryNodeID: entry.ID,
		ExitNodeID:  exit.ID,
		ActorID:     "admin-1",
		Contour:     "web",
	})
	if err != nil {
		t.Fatalf("LinkExitNode: %v", err)
	}
	if !res.ExitACLAutoUpdated {
		t.Fatal("expected Exit Stealth ACL to be automatically updated with Entry IP")
	}
	ifaces, _ := db.ListNodeInterfaces(ctx, exit.ID)
	foundEntryIP := false
	for _, cidr := range ifaces[0].AllowedSources {
		if cidr == "198.51.100.10/32" {
			foundEntryIP = true
		}
	}
	if !foundEntryIP {
		t.Fatalf("expected 198.51.100.10/32 in exit allowed_sources, got %v", ifaces[0].AllowedSources)
	}

	// 2. Entry agent reports its on-host generated PublicKey -> CP auto-creates infra peer on Exit.
	entryPub1 := "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC="
	entryPub2 := "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD="
	repJSON, _ := json.Marshal(&fleet.UplinksReport{
		Enabled:      true,
		Mode:         "auto",
		ActiveUplink: res.Uplink.Name,
		Uplinks: []fleet.UplinkStatus{
			{Name: res.Uplink.Name, ExitNodeID: exit.ID, Priority: 1, State: "up", Active: true, PublicKey: entryPub1},
		},
	})
	if err = svc.HandleReport(ctx, entry, &fleet.ReportInput{
		ReconciledGeneration: res.EntryDesiredGen,
		Health:               "healthy",
		Uplinks:              repJSON,
	}); err != nil {
		t.Fatalf("HandleReport 1: %v", err)
	}

	peers, _, err := db.ListPeers(ctx, &store.PeerFilter{NodeID: exit.ID, Limit: 20})
	if err != nil || len(peers) != 1 || peers[0].PublicKey != entryPub1 || peers[0].DeviceType != domain.DeviceInfra {
		t.Fatalf("expected DeviceInfra peer registered on Exit with Entry public key, got %+v err=%v", peers, err)
	}

	// 2b. Entry rotates its on-host key -> Exit infra peer is updated in-place without ErrConflict (C-05).
	rotJSON, _ := json.Marshal(&fleet.UplinksReport{
		Enabled:      true,
		Mode:         "auto",
		ActiveUplink: res.Uplink.Name,
		Uplinks: []fleet.UplinkStatus{
			{Name: res.Uplink.Name, ExitNodeID: exit.ID, Priority: 1, State: "up", Active: true, PublicKey: entryPub2},
		},
	})
	if err = svc.HandleReport(ctx, entry, &fleet.ReportInput{
		ReconciledGeneration: res.EntryDesiredGen,
		Health:               "healthy",
		Uplinks:              rotJSON,
	}); err != nil {
		t.Fatalf("HandleReport rotate: %v", err)
	}
	peers, _, _ = db.ListPeers(ctx, &store.PeerFilter{NodeID: exit.ID, Limit: 20})
	if len(peers) != 1 || peers[0].PublicKey != entryPub2 {
		t.Fatalf("expected in-place rotated infra peer key %q, got %+v", entryPub2, peers)
	}

	// 3. Subsequent report with failover -> emits uplink.failover event.
	failJSON, _ := json.Marshal(&fleet.UplinksReport{
		Enabled:          true,
		Mode:             "auto",
		ActiveUplink:     "",
		KillSwitchActive: true,
		Uplinks: []fleet.UplinkStatus{
			{Name: res.Uplink.Name, ExitNodeID: exit.ID, Priority: 1, State: "down", Active: false, PublicKey: entryPub2},
		},
	})
	if err = svc.HandleReport(ctx, entry, &fleet.ReportInput{
		ReconciledGeneration: res.EntryDesiredGen,
		Health:               "healthy",
		Uplinks:              failJSON,
	}); err != nil {
		t.Fatalf("HandleReport 2: %v", err)
	}

	// 4. Recovery from full kill-switch must emit uplink.recovered (M-05).
	if err = svc.HandleReport(ctx, entry, &fleet.ReportInput{
		ReconciledGeneration: res.EntryDesiredGen,
		Health:               "healthy",
		Uplinks:              rotJSON,
	}); err != nil {
		t.Fatalf("HandleReport recover: %v", err)
	}

	sawFailover, sawRecovered := false, false
	for len(events) > 0 {
		ev := <-events
		if ev.Type == "uplink.failover" {
			sawFailover = true
		}
		if ev.Type == "uplink.recovered" {
			sawRecovered = true
		}
	}
	if !sawFailover || !sawRecovered {
		t.Fatalf("expected uplink.failover=%v and uplink.recovered=%v on plugins.Bus", sawFailover, sawRecovered)
	}
	// C-10: reject shell/nft injection in FWMark.
	if _, err := fleet.NormalizeUplinksPolicy(&fleet.UplinksPolicy{FWMark: "0x10; drop"}); err == nil {
		t.Fatal("expected error for invalid fwmark")
	}
}
