// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/NeziaProject/nezia/internal/core/ulm"
)

type fakeUpstream struct {
	mu    sync.Mutex
	calls int
	ip    [4]byte
	label string
}

func (f *fakeUpstream) Exchange(_ context.Context, query []byte, txID uint16) (resp []byte, label string, err error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()

	var p dnsmessage.Parser
	hdr, err := p.Start(query)
	if err != nil {
		return nil, "", err
	}
	q, err := p.Question()
	if err != nil {
		return nil, "", err
	}
	var msg dnsmessage.Message
	msg.ID = txID
	msg.Response = true
	msg.RecursionDesired = hdr.RecursionDesired
	msg.RecursionAvailable = true
	msg.Questions = []dnsmessage.Question{q}
	msg.Answers = []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{
			Name:  q.Name,
			Type:  dnsmessage.TypeA,
			Class: dnsmessage.ClassINET,
			TTL:   300,
		},
		Body: &dnsmessage.AResource{A: f.ip},
	}}
	raw, err := msg.Pack()
	return raw, f.label, err
}

type fakeInjector struct {
	mu      sync.Mutex
	batches [][]string
}

func (f *fakeInjector) InjectIPs(_ context.Context, ips []string, _ time.Duration) error {
	f.mu.Lock()
	f.batches = append(f.batches, append([]string(nil), ips...))
	f.mu.Unlock()
	return nil
}

func (f *fakeInjector) LiveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.batches)
}

func packQuery(t *testing.T, id uint16, name string, qtype dnsmessage.Type) []byte {
	t.Helper()
	var msg dnsmessage.Message
	msg.ID = id
	msg.RecursionDesired = true
	msg.Questions = []dnsmessage.Question{{
		Name:  dnsmessage.MustNewName(name),
		Type:  qtype,
		Class: dnsmessage.ClassINET,
	}}
	raw, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDNSServerSplitUpstreamSyncInjectCacheAndAAAAFilter(t *testing.T) {
	t.Parallel()

	direct := &fakeUpstream{ip: [4]byte{192, 0, 2, 10}, label: "direct-ru"}
	vpnUp := &fakeUpstream{ip: [4]byte{198, 51, 100, 77}, label: "vpn-nl"}
	inj := &fakeInjector{}

	srv := NewDNSServer(direct, vpnUp, inj, nil)
	eng := ulm.NewRadixEngine()
	eng.Add("openai.com", ulm.RouteVPN, "ai")
	srv.SwapEngine(eng)

	ctx := context.Background()

	// 1. Direct RU domain -> hits direct upstream, does NOT inject into @vpn_dst.
	resp1, err := srv.HandleQuery(ctx, packQuery(t, 101, "ya.ru.", dnsmessage.TypeA))
	if err != nil || len(resp1) < 12 {
		t.Fatalf("direct query failed: %v", err)
	}
	if direct.calls != 1 || vpnUp.calls != 0 || inj.LiveCount() != 0 {
		t.Fatalf("unexpected direct counts: direct=%d vpn=%d inj=%d", direct.calls, vpnUp.calls, inj.LiveCount())
	}

	// 2. VPN domain -> hits VPN upstream AND synchronously injects IPv4 into @vpn_dst before returning.
	resp2, err := srv.HandleQuery(ctx, packQuery(t, 202, "chat.openai.com.", dnsmessage.TypeA))
	if err != nil || len(resp2) < 12 {
		t.Fatalf("vpn query failed: %v", err)
	}
	if vpnUp.calls != 1 || len(inj.batches) != 1 || inj.batches[0][0] != "198.51.100.77" {
		t.Fatalf("expected sync @vpn_dst injection, vpn=%d batches=%v", vpnUp.calls, inj.batches)
	}

	// 3. Second identical VPN query hits cache (vpnUp.calls stays 1!) and rewrites TxID cleanly.
	resp3, err := srv.HandleQuery(ctx, packQuery(t, 303, "chat.openai.com.", dnsmessage.TypeA))
	if err != nil || len(resp3) < 12 {
		t.Fatalf("cached vpn query failed: %v", err)
	}
	if vpnUp.calls != 1 {
		t.Fatalf("expected cache hit (vpnUp.calls=1), got %d", vpnUp.calls)
	}

	// 4. AAAA query for VPN domain returns synthetic empty NOERROR without calling upstream.
	resp4, err := srv.HandleQuery(ctx, packQuery(t, 404, "chat.openai.com.", dnsmessage.TypeAAAA))
	if err != nil || len(resp4) < 12 {
		t.Fatalf("AAAA filter query failed: %v", err)
	}
	if vpnUp.calls != 1 {
		t.Fatalf("AAAA filter should not hit upstream, vpnUp.calls=%d", vpnUp.calls)
	}
}

func TestBrainNFTNonDestructiveAndSafeHTTPClientBlocksLoopback(t *testing.T) {
	t.Parallel()

	base, err := RenderBrainBaseNFT(&BrainNFTConfig{
		ClientIfaces: []string{"awg-clients"},
		UplinkIfaces: []string{"awg-nl", "awg-fi"},
		WANInterface: "eth0",
		DNSPort:      5353,
		BlockDoT:     true,
	})
	if err != nil {
		t.Fatalf("RenderBrainBaseNFT: %v", err)
	}
	if strings.Contains(base, "delete table inet brain") || strings.Contains(base, "flush set inet brain vpn_dst") {
		t.Fatalf("base nft script must NEVER wipe live @vpn_dst:\n%s", base)
	}
	if !strings.Contains(base, "redirect to :5353") || !strings.Contains(base, "meta mark set 0x10") || !strings.Contains(base, "tcp dport 853 reject") {
		t.Fatalf("missing expected rules in table inet brain:\n%s", base)
	}

	cidrs := RenderCIDRSetUpdate([]string{"198.51.100.0/24"}, []string{"203.0.113.0/24"})
	if strings.Contains(cidrs, "vpn_dst") {
		t.Fatalf("CIDR refresh must never touch vpn_dst:\n%s", cidrs)
	}

	// Anti-SSRF check: NewSafeHTTPClient must refuse 127.0.0.1 connections.
	cli := NewSafeHTTPClient(0)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://127.0.0.1:1/test", http.NoBody)
	resp, err := cli.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("expected anti-SSRF dialer to block loopback IP")
	}
}
