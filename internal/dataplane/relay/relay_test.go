// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type stubRunner struct {
	calls   []string
	ruleset string
}

func (s *stubRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	s.calls = append(s.calls, cmd)
	if strings.Contains(cmd, "list ruleset") {
		return []byte(s.ruleset), nil
	}
	return nil, nil
}

func TestBuildNFTAndForwardDropHook(t *testing.T) {
	t.Parallel()

	rules := []agentv1.RelayRule{
		{ID: 7, Protocol: "udp", ListenPort: 44321, TargetHost: "198.51.100.10", TargetPort: 45921},
	}
	doc, err := BuildNFTDocument(rules)
	if err != nil {
		t.Fatalf("BuildNFTDocument: %v", err)
	}
	if !strings.Contains(doc, "dnat to 198.51.100.10:45921") || !strings.Contains(doc, "nezia-relay-in-7") {
		t.Fatalf("unexpected nft doc: %s", doc)
	}

	sr := &stubRunner{ruleset: "table inet filter {\n\tchain forward {\n\t\ttype filter hook forward priority 0; policy drop;\n\t}\n}\n"}
	n, err := SyncWith(context.Background(), sr, rules, false, nil)
	if err != nil || n != 1 {
		t.Fatalf("SyncWith: n=%d err=%v", n, err)
	}
	joined := strings.Join(sr.calls, "\n")
	if !strings.Contains(joined, "ct status dnat ip daddr 198.51.100.10 udp dport 45921") {
		t.Fatalf("expected forward-drop hook insertion, calls:\n%s", joined)
	}
}

func TestParseNFTStats(t *testing.T) {
	t.Parallel()

	raw := `{"nftables":[{"rule":{"comment":"nezia-relay-in-7","expr":[{"counter":{"packets":10,"bytes":2048}}]}},{"rule":{"comment":"nezia-relay-out-7","expr":[{"counter":{"packets":9,"bytes":4096}}]}}]}`
	stats := ParseNFTStats([]byte(raw))
	if len(stats) != 1 || stats[0].RelayID != 7 || stats[0].BytesIn != 2048 || stats[0].BytesOut != 4096 {
		t.Fatalf("ParseNFTStats mismatch: %+v", stats)
	}
}
