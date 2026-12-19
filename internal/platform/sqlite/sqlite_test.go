// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nezia.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestFullDomainRoundtripAndBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)

	// User (UUID PK + optional Telegram ID)
	tgID := int64(100042)
	u := &domain.User{TelegramID: &tgID, Username: "alice", FirstName: "Alice", Language: "ru"}
	if err := db.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	gotU, err := db.GetUserByTelegramID(ctx, tgID)
	if err != nil || gotU.ID != u.ID {
		t.Fatalf("GetUserByTelegramID: got=%+v err=%v", gotU, err)
	}

	// Node + multi-interface + relay
	n := &domain.Node{
		Name:           "exit-1",
		Role:           domain.NodeRoleExit,
		Engine:         domain.EngineKernel,
		Endpoint:       "198.51.100.10:45921",
		AgentTokenHash: auth.HashToken("node-secret-token-value"),
	}
	if err = db.CreateNode(ctx, n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if err = db.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID: n.ID, Name: "awg-home", Protocol: domain.ProtocolAWG, Engine: domain.EngineKernel,
		ListenPort: 42791, SubnetPrefix: "10.8.1", IsPrimary: true,
	}); err != nil {
		t.Fatalf("UpsertNodeInterface: %v", err)
	}
	ifaces, err := db.ListNodeInterfaces(ctx, n.ID)
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "awg-home" {
		t.Fatalf("ListNodeInterfaces: %+v err=%v", ifaces, err)
	}

	relay := &domain.RelayForward{
		TargetNodeID: n.ID, Protocol: domain.RelayProtoUDP,
		ListenHost: "203.0.113.20", ListenPort: 44321, TargetPort: 45921,
		Region: "RU", Label: "Moscow Relay", IsDefault: true, Enabled: true,
	}
	if err = db.CreateRelay(ctx, relay); err != nil {
		t.Fatalf("CreateRelay: %v", err)
	}

	// Peer (Amnis router with S2S CIDR) + Delivery token
	p := &domain.Peer{
		UserID: u.ID, NodeID: n.ID, InterfaceName: "awg-home", Protocol: domain.ProtocolAWG,
		ClientID: "pub-router-1", Name: "Home Keenetic", Status: domain.PeerStatusActive,
		DeviceType: domain.DeviceRouter, PublicKey: "pub-router-1",
		AllowedIPs: "10.8.1.2/32", RoutedCIDRs: "192.168.1.0/24",
	}
	if err = db.CreatePeer(ctx, p); err != nil {
		t.Fatalf("CreatePeer: %v", err)
	}
	// Active IP uniqueness constraint must reject duplicate active IP on same interface
	dup := *p
	dup.ID = ""
	dup.ClientID = "pub-router-2"
	if err = db.CreatePeer(ctx, &dup); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate active IP, got %v", err)
	}

	peers, total, err := db.ListPeers(ctx, &store.PeerFilter{NodeID: n.ID, Query: "Keenetic"})
	if err != nil || total != 1 || len(peers) != 1 || peers[0].RoutedCIDRs != "192.168.1.0/24" {
		t.Fatalf("ListPeers: len=%d total=%d err=%v", len(peers), total, err)
	}

	dt := &domain.DeliveryToken{PeerID: p.ID, TokenHash: auth.HashToken("share-secret")}
	if err = db.CreateDeliveryToken(ctx, dt); err != nil {
		t.Fatalf("CreateDeliveryToken: %v", err)
	}
	if err = db.TouchDeliveryToken(ctx, dt.ID, time.Now().UTC()); err != nil {
		t.Fatalf("TouchDeliveryToken: %v", err)
	}
	gotDT, err := db.GetDeliveryTokenByHash(ctx, dt.TokenHash)
	if err != nil || gotDT.AccessCount != 1 {
		t.Fatalf("GetDeliveryTokenByHash: %+v err=%v", gotDT, err)
	}

	// Ticket + Audit + Settings + Hot VACUUM INTO Backup
	tk := &domain.Ticket{UserID: u.ID, Subject: "Router help"}
	if err = db.CreateTicket(ctx, tk, &domain.TicketMessage{Sender: "user", Body: "Need MTU"}); err != nil {
		t.Fatalf("CreateTicket: %v", err)
	}
	gotTk, err := db.GetTicketByID(ctx, tk.ID)
	if err != nil || len(gotTk.Messages) != 1 {
		t.Fatalf("GetTicketByID: %+v err=%v", gotTk, err)
	}
	if err = db.UpsertSetting(ctx, &domain.SystemSetting{Key: "auto_approve", Value: "true"}); err != nil {
		t.Fatalf("UpsertSetting: %v", err)
	}
	if err = db.InsertAuditLog(ctx, &domain.AuditLog{ActorID: "admin", Action: "create_peer", TargetID: p.ID}); err != nil {
		t.Fatalf("InsertAuditLog: %v", err)
	}

	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if err = db.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	restored, err := Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("Open backup: %v", err)
	}
	defer func() { _ = restored.Close() }()
	restoredPeer, err := restored.GetPeerByID(ctx, p.ID)
	if err != nil || restoredPeer.Name != "Home Keenetic" {
		t.Fatalf("backup verification failed: %+v err=%v", restoredPeer, err)
	}
}

func TestConcurrencyWALAndAtomicTokens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)

	// 1. Atomic setup token consumption: exactly 1 of 10 concurrent callers succeeds
	tokHash := auth.HashToken("ephemeral-setup-token")
	if err := db.CreateSetupToken(ctx, &domain.SetupToken{
		TokenHash: tokHash,
		ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateSetupToken: %v", err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := db.ConsumeSetupToken(ctx, tokHash, time.Now().UTC()); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 setup token winner, got %d", wins.Load())
	}

	// 2. TOTP anti-replay atomicity
	exp := time.Now().UTC().Add(2 * time.Minute)
	if err := db.RecordTOTPReplay(ctx, "scope-1", "123456", exp); err != nil {
		t.Fatalf("first RecordTOTPReplay failed: %v", err)
	}
	if err := db.RecordTOTPReplay(ctx, "scope-1", "123456", exp); !errors.Is(err, domain.ErrReplayDetected) {
		t.Fatalf("expected ErrReplayDetected, got %v", err)
	}

	// 3. Concurrent BumpNodeGeneration + concurrent reads across split WAL pools
	n := &domain.Node{Name: "stress-node", AgentTokenHash: auth.HashToken("stress-tok")}
	if err := db.CreateNode(ctx, n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	const workers = 20
	errCh := make(chan error, workers*2)
	for i := range workers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := db.BumpNodeGeneration(ctx, n.ID); err != nil {
				errCh <- fmt.Errorf("bump: %w", err)
			}
		}()
		go func(idx int) {
			defer wg.Done()
			if _, err := db.GetNodeByID(ctx, n.ID); err != nil {
				errCh <- fmt.Errorf("read %d: %w", idx, err)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	finalNode, err := db.GetNodeByID(ctx, n.ID)
	if err != nil || finalNode.DesiredGeneration != workers {
		t.Fatalf("expected generation=%d, got %+v err=%v", workers, finalNode, err)
	}
}

func TestPeerMonthlyTrafficAggregation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)

	u := &domain.User{Username: "alice", FirstName: "Alice"}
	if err := db.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	n := &domain.Node{Name: "m-node", AgentTokenHash: auth.HashToken("m-tok")}
	if err := db.CreateNode(ctx, n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	p1 := &domain.Peer{UserID: u.ID, NodeID: n.ID, ClientID: "c1", Name: "Phone", AllowedIPs: "10.9.0.2/32"}
	p2 := &domain.Peer{UserID: u.ID, NodeID: n.ID, ClientID: "c2", Name: "Laptop", AllowedIPs: "10.9.0.3/32"}
	if err := db.CreatePeer(ctx, p1); err != nil {
		t.Fatalf("CreatePeer p1: %v", err)
	}
	if err := db.CreatePeer(ctx, p2); err != nil {
		t.Fatalf("CreatePeer p2: %v", err)
	}

	if err := db.AddPeerMonthlyTraffic(ctx, p1.ID, "2026-11", 1000, 2000); err != nil {
		t.Fatalf("AddPeerMonthlyTraffic nov: %v", err)
	}
	if err := db.AddPeerMonthlyTraffic(ctx, p1.ID, "2026-12", 100, 200); err != nil {
		t.Fatalf("AddPeerMonthlyTraffic dec1: %v", err)
	}
	if err := db.AddPeerMonthlyTraffic(ctx, p1.ID, "2026-12", 50, 75); err != nil {
		t.Fatalf("AddPeerMonthlyTraffic dec2: %v", err)
	}
	if err := db.AddPeerMonthlyTraffic(ctx, p2.ID, "2026-12", 300, 400); err != nil {
		t.Fatalf("AddPeerMonthlyTraffic dec3: %v", err)
	}

	peerDec, err := db.ListPeerMonthlyTraffic(ctx, "2026-12")
	if err != nil {
		t.Fatalf("ListPeerMonthlyTraffic: %v", err)
	}
	if peerDec[p1.ID].RxBytes != 150 || peerDec[p1.ID].TxBytes != 275 {
		t.Fatalf("unexpected p1 dec totals: %+v", peerDec[p1.ID])
	}
	if peerDec[p2.ID].RxBytes != 300 || peerDec[p2.ID].TxBytes != 400 {
		t.Fatalf("unexpected p2 dec totals: %+v", peerDec[p2.ID])
	}

	userDec, err := db.ListUserMonthlyTraffic(ctx, "2026-12")
	if err != nil {
		t.Fatalf("ListUserMonthlyTraffic: %v", err)
	}
	if got := userDec[u.ID]; got.PeerCount != 2 || got.RxBytes != 450 || got.TxBytes != 675 {
		t.Fatalf("unexpected user dec totals: %+v", got)
	}
}
