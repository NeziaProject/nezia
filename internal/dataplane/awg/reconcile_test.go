// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package awg

import (
	"context"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type memTarget struct {
	files map[string][]byte
	cmds  []string
}

func (m *memTarget) Exec(_ context.Context, args ...string) ([]byte, error) {
	m.cmds = append(m.cmds, strings.Join(args, " "))
	return nil, nil
}

func (m *memTarget) ReadFile(_ context.Context, p string) ([]byte, error) {
	return m.files[p], nil
}

func (m *memTarget) WriteFile(_ context.Context, p string, data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.files[p] = cp
	return nil
}

func TestSyncSafeMergeAndBackup(t *testing.T) {
	t.Parallel()

	initial := "[Interface]\nListenPort = 45921\nHeaderProtectionKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n\n" +
		"[Peer]\nPublicKey = ext-peer-1\nAllowedIPs = 10.8.1.9/32\n"
	mt := &memTarget{files: map[string][]byte{"/etc/amnezia/amneziawg/awg0.conf": []byte(initial)}}
	sc := &ServerConfig{Tool: "awg", ConfigPath: "/etc/amnezia/amneziawg/awg0.conf"}

	// Safe-Merge preserves ext-peer-1 and reports it in ExternalPeers
	res, err := Sync(context.Background(), mt, sc, []agentv1.Peer{
		{PublicKey: "managed-peer-1", AllowedIPs: "10.8.1.2/32"},
	}, true)
	if err != nil {
		t.Fatalf("Sync safeMerge: %v", err)
	}
	if res.Added != 1 || res.Removed != 0 || len(res.ExternalPeers) != 1 || res.ExternalPeers[0].PublicKey != "ext-peer-1" {
		t.Fatalf("unexpected SafeMerge result: %+v", res)
	}
	if string(mt.files[sc.ConfigPath+".nezia.bak"]) != initial {
		t.Fatal("pre-reconcile backup mismatch")
	}
	written := string(mt.files[sc.ConfigPath])
	if !strings.Contains(written, "ext-peer-1") || !strings.Contains(written, "managed-peer-1") {
		t.Fatalf("SafeMerge must preserve external peer: %s", written)
	}

	// Non-SafeMerge prunes unknown peers
	res2, err := Sync(context.Background(), mt, sc, []agentv1.Peer{
		{PublicKey: "managed-peer-1", AllowedIPs: "10.8.1.2/32"},
	}, false)
	if err != nil || res2.Removed != 1 || len(res2.ExternalPeers) != 0 {
		t.Fatalf("non-SafeMerge prune mismatch: %+v err=%v", res2, err)
	}
}

func TestParseShowDump(t *testing.T) {
	t.Parallel()

	dump := "priv\tpub\t45921\toff\npeerPub1\t(none)\t198.51.100.1:51234\t10.8.1.2/32\t1700000100\t12345\t67890\t25\n"
	got := ParseShowDump(dump, "awg0")
	if len(got) != 1 || got[0].ClientID != "peerPub1" || got[0].RX != 12345 || got[0].TX != 67890 || got[0].LastHandshake != 1700000100 {
		t.Fatalf("ParseShowDump mismatch: %+v", got)
	}
}

func FuzzParsePeerBlocks(f *testing.F) {
	f.Add("[Interface]\nListenPort = 51820\n[Peer]\nPublicKey = abc\nAllowedIPs = 10.8.1.2/32\n")
	f.Add("")
	f.Fuzz(func(_ *testing.T, input string) {
		_, _ = ParsePeerBlocks(input)
	})
}

func TestSyncReconcilesKernelRoutesForRoutedCIDRs(t *testing.T) {
	t.Parallel()

	initial := "[Interface]\nAddress = 10.8.1.1/24\nListenPort = 443\n\n" +
		"[Peer]\nPublicKey = router-1\nAllowedIPs = 10.8.1.3/32, 198.51.100.0/24\n"
	mt := &memTarget{files: map[string][]byte{"/etc/amnezia/amneziawg/awg0.conf": []byte(initial)}}
	sc := &ServerConfig{Tool: "awg", ConfigPath: "/etc/amnezia/amneziawg/awg0.conf"}

	// Replace 198.51.100.0/24 with 203.0.113.0/24 + keep 10.8.1.3/32 (covered by interface subnet).
	_, err := Sync(context.Background(), mt, sc, []agentv1.Peer{
		{PublicKey: "router-1", AllowedIPs: "10.8.1.3/32, 203.0.113.0/24"},
		{PublicKey: "mobile-1", AllowedIPs: "10.8.1.4/32"},
	}, false)
	if err != nil {
		t.Fatalf("Sync routed_cidrs: %v", err)
	}

	joined := strings.Join(mt.cmds, "\n")
	if !strings.Contains(joined, "ip route del 198.51.100.0/24 dev awg0") {
		t.Fatalf("expected stale route deletion, got cmds:\n%s", joined)
	}
	if !strings.Contains(joined, "ip route replace 203.0.113.0/24 dev awg0") {
		t.Fatalf("expected routed_cidrs route replace, got cmds:\n%s", joined)
	}
	if strings.Contains(joined, "10.8.1.3/32") || strings.Contains(joined, "10.8.1.4/32") {
		t.Fatalf("must not touch routes covered by interface subnet 10.8.1.0/24:\n%s", joined)
	}

	// Removing router-1 must remove 203.0.113.0/24 kernel route cleanly.
	mt.cmds = nil
	_, err = Sync(context.Background(), mt, sc, []agentv1.Peer{
		{PublicKey: "mobile-1", AllowedIPs: "10.8.1.4/32"},
	}, false)
	if err != nil {
		t.Fatalf("Sync prune routed_cidrs: %v", err)
	}
	if !strings.Contains(strings.Join(mt.cmds, "\n"), "ip route del 203.0.113.0/24 dev awg0") {
		t.Fatalf("expected route del when peer removed, got cmds: %v", mt.cmds)
	}
}
