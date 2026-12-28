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
	// P1-3: WAN traffic to :5353 must be explicitly dropped after lo & client_ifaces accepts.
	if !strings.Contains(base, `iifname "lo" udp dport 5353 accept`) ||
		!strings.Contains(base, `udp dport 5353 drop`) ||
		!strings.Contains(base, `tcp dport 5353 drop`) {
		t.Fatalf("missing WAN drop rules for embedded DNS in input_dns:\n%s", base)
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

func TestLegacyBrainSafeAdoptionConflictsAndNonWildcardDNSBind(t *testing.T) {
	t.Parallel()

	// P0-6: parse legacy `set vpn_dst` without flags dynamic + restore live IPv4 elements.
	if setHasDynamicFlag("table inet brain {\n\tset vpn_dst {\n\t\ttype ipv4_addr\n\t\ttimeout 2h\n\t}\n}") {
		t.Fatal("expected legacy vpn_dst without flags dynamic to be detected")
	}
	if !setHasDynamicFlag("table inet brain {\n\tset vpn_dst {\n\t\ttype ipv4_addr\n\t\tflags dynamic,timeout\n\t}\n}") {
		t.Fatal("expected modern vpn_dst with flags dynamic to pass")
	}
	nftJSON := []byte(`{"nftables":[{"set":{"name":"vpn_dst","elem":["198.51.100.10",{"elem":{"val":"203.0.113.20","expires":3600}}]}}]}`)
	ips := parseNFTSetIPv4Elements(nftJSON)
	if len(ips) != 2 || ips[0] != "198.51.100.10" || ips[1] != "203.0.113.20" {
		t.Fatalf("parseNFTSetIPv4Elements = %v", ips)
	}
	restoreDoc := RenderVPNDstRestore(ips, 7200)
	if !strings.Contains(restoreDoc, "198.51.100.10 timeout 7200s") || !strings.Contains(restoreDoc, "203.0.113.20 timeout 7200s") {
		t.Fatalf("unexpected restore script:\n%s", restoreDoc)
	}

	// P1-2: external input policy drop without :5353 and external dnat :53 detection.
	ruleset := `table inet filter {
	chain input {
		type filter hook input priority 0; policy drop;
		tcp dport 22 accept
	}
}
table ip nat {
	chain prerouting {
		type nat hook prerouting priority dstnat; policy accept;
		udp dport 53 dnat to 127.0.0.1:5354
	}
}`
	inDrops, dnat53 := FindExternalSmartEntryConflicts(ruleset, 5353)
	if len(inDrops) != 1 || inDrops[0].table != "filter" {
		t.Fatalf("expected 1 external input drop conflict, got %+v", inDrops)
	}
	if len(dnat53) != 1 || !strings.Contains(dnat53[0], "ip nat/prerouting") {
		t.Fatalf("expected 1 external dnat :53 conflict, got %+v", dnat53)
	}

	// P1-3: resolveClientDNSListenAddrs binds 127.0.0.1:<port> (never wildcard ":5353").
	addrs := resolveClientDNSListenAddrs([]string{"nonexistent-awg0"}, 5353)
	if len(addrs) != 1 || addrs[0] != "127.0.0.1:5353" {
		t.Fatalf("resolveClientDNSListenAddrs = %v, want [127.0.0.1:5353]", addrs)
	}
}

func TestNFTInjectorSyncFromKernelPopulatesLiveCountAndDedup(t *testing.T) {
	t.Parallel()

	var execCalls int
	inj := NewNFTInjector()
	inj.execFn = func(_ context.Context, _ string) error {
		execCalls++
		return nil
	}
	inj.listFn = func(_ context.Context) ([]byte, error) {
		return []byte(`{"nftables":[{"set":{"name":"vpn_dst","elem":["198.51.100.10",{"elem":{"val":"203.0.113.20","expires":6000}},{"elem":{"val":"192.0.2.30","expires":300}}]}}]}`), nil
	}

	if got := inj.SyncFromKernel(context.Background()); got != 3 {
		t.Fatalf("SyncFromKernel live count = %d, want 3", got)
	}
	if got := inj.LiveCount(); got != 3 {
		t.Fatalf("LiveCount after SyncFromKernel = %d, want 3", got)
	}
	// Already-populated IP with >50% TTL left must be deduplicated without invoking nft.
	if err := inj.InjectIPs(context.Background(), []string{"203.0.113.20"}, 2*time.Hour); err != nil {
		t.Fatalf("InjectIPs dedup: %v", err)
	}
	if execCalls != 0 {
		t.Fatalf("expected 0 nft exec calls for kernel-seeded fresh IP, got %d", execCalls)
	}
	// Soon-to-expire IP (300s < 50% of 2h) must refresh via nft.
	if err := inj.InjectIPs(context.Background(), []string{"192.0.2.30"}, 2*time.Hour); err != nil {
		t.Fatalf("InjectIPs refresh: %v", err)
	}
	if execCalls != 1 {
		t.Fatalf("expected 1 nft exec call for soon-to-expire IP, got %d", execCalls)
	}
}
