// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package driver

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestHostTargetAtomicWrite0600(t *testing.T) {
	t.Parallel()
	ht := &HostTarget{}
	p := filepath.Join(t.TempDir(), "sub", "awg0.conf")
	if err := ht.WriteFile(context.Background(), p, []byte("[Interface]\nListenPort = 45921\n")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 perm, got %o", info.Mode().Perm())
	}
	got, err := ht.ReadFile(context.Background(), p)
	if err != nil || string(got) != "[Interface]\nListenPort = 45921\n" {
		t.Fatalf("ReadFile mismatch: %q err=%v", string(got), err)
	}
}

func TestParseAWGFullStripsPrivateKeyAndEnrichesNames(t *testing.T) {
	t.Parallel()

	conf := `[Interface]
PrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
Address = 10.200.40.1/24
ListenPort = 45921
HeaderProtectionKey = BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=
PostUp = iptables -A FORWARD -i %i -j ACCEPT

# Name = Laptop
[Peer]
PublicKey = pub-1
AllowedIPs = 10.200.40.2/32

[Peer]
PublicKey = pub-2
AllowedIPs = 10.200.40.3/32
`
	ct := `[{"clientId":"pub-2","userData":{"clientName":"Phone"}}]`
	iface, peers, subnet := ParseAWGFull(conf, ct)
	if _, leaked := iface["PrivateKey"]; leaked {
		t.Fatal("PrivateKey must NEVER be exported by ParseAWGFull")
	}
	if _, leaked := iface["PostUp"]; leaked {
		t.Fatal("PostUp must NEVER be exported by ParseAWGFull")
	}
	if subnet != "10.200.40" || iface["ListenPort"] != "45921" {
		t.Fatalf("unexpected iface/subnet: subnet=%q iface=%+v", subnet, iface)
	}
	if len(peers) != 2 || peers[0].ClientName != "Laptop" || peers[1].ClientName != "Phone" {
		t.Fatalf("unexpected peers: %+v", peers)
	}
}
