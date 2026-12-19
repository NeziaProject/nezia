// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package xray

import (
	"context"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type memXrayTarget struct {
	files    map[string][]byte
	restarts int
}

func (m *memXrayTarget) ReadFile(_ context.Context, p string) ([]byte, error) { return m.files[p], nil }

func (m *memXrayTarget) WriteFile(_ context.Context, p string, data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.files[p] = cp
	return nil
}
func (m *memXrayTarget) Restart(_ context.Context) error { m.restarts++; return nil }

func TestXraySyncMultiProtocolSafeMergeAndIdempotency(t *testing.T) {
	t.Parallel()

	rawJSON := `{"inbounds":[{"tag":"vless-in","protocol":"vless","port":443,"settings":{"clients":[{"id":"ext-uuid-1","flow":"xtls-rprx-vision","email":"legacy@local"}]}}]}`
	mt := &memXrayTarget{files: map[string][]byte{"/opt/amnezia/xray/server.json": []byte(rawJSON)}}
	sc := &ServerConfig{Container: "amnezia-xray", ConfigPath: "/opt/amnezia/xray/server.json", InboundTag: "vless-in", Flow: DefaultFlow}

	// Safe-Merge adds new UUID while preserving ext-uuid-1 and backing up server.json
	res, err := Sync(context.Background(), mt, sc, []agentv1.XrayClient{{ID: "new-uuid-2"}}, true)
	if err != nil {
		t.Fatalf("Sync safeMerge: %v", err)
	}
	if res.Added != 1 || res.Removed != 0 || len(res.ExternalClients) != 1 || mt.restarts != 1 {
		t.Fatalf("unexpected result: %+v restarts=%d", res, mt.restarts)
	}
	if !strings.Contains(string(mt.files[sc.ConfigPath]), "ext-uuid-1") || !strings.Contains(string(mt.files[sc.ConfigPath]), "new-uuid-2") {
		t.Fatalf("expected both clients in server.json: %s", string(mt.files[sc.ConfigPath]))
	}

	// Steady-state reconcile skips restart
	res2, err := Sync(context.Background(), mt, sc, []agentv1.XrayClient{{ID: "ext-uuid-1"}, {ID: "new-uuid-2"}}, false)
	if err != nil || res2.Added != 0 || res2.Removed != 0 || mt.restarts != 1 {
		t.Fatalf("steady state should not restart: %+v restarts=%d err=%v", res2, mt.restarts, err)
	}

	// Adopt parser extracts protocol, port, and clients
	proto, port, adopted, err := ParseClientsFromServerJSON(mt.files[sc.ConfigPath])
	if err != nil || proto != "vless" || port != 443 || len(adopted) != 2 {
		t.Fatalf("ParseClientsFromServerJSON: proto=%s port=%d len=%d err=%v", proto, port, len(adopted), err)
	}
}
