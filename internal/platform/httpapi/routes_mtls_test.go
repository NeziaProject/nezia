// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func TestSettingsMTLSAndInterfaceStealthACL(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	srv := New(&Config{
		ServiceToken: "svc-secret",
		PKIDir:       t.TempDir(),
	}, db, nil, nil, nil)
	var restarted atomic.Bool
	srv.SetRestartHook(func() { restarted.Store(true) })

	// Create CP node + remote exit node with interface.
	cpNode := &domain.Node{Name: "cp-1", Role: domain.NodeRoleStandalone, Status: domain.NodeStatusActive, Endpoint: "198.51.100.1:443", AgentTokenHash: "h-cp"}
	exitNode := &domain.Node{Name: "nl-exit-1", Role: domain.NodeRoleExit, Status: domain.NodeStatusActive, Endpoint: "198.51.100.20:51820", AgentTokenHash: "h-exit"}
	if err = db.CreateNode(ctx, cpNode); err != nil {
		t.Fatalf("CreateNode cp: %v", err)
	}
	if err = db.CreateNode(ctx, exitNode); err != nil {
		t.Fatalf("CreateNode exit: %v", err)
	}
	_ = db.UpsertSetting(ctx, &domain.SystemSetting{Key: fleet.SettingCPOTANodeID, Value: cpNode.ID})
	if err = db.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID: exitNode.ID, Name: "awg0", Protocol: domain.ProtocolAWG, Engine: domain.EngineKernel, ListenPort: 51820, IsPrimary: true,
	}); err != nil {
		t.Fatalf("UpsertNodeInterface: %v", err)
	}

	h := srv.Handler()

	// 1. Enable Fleet mTLS via PUT /api/v1/settings/mtls
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/mtls", bytes.NewBufferString(`{"enabled":true,"addr":":8443"}`))
	req.Header.Set("X-Service-Token", "svc-secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /settings/mtls status=%d body=%s", rec.Code, rec.Body.String())
	}
	st, err := db.GetSetting(ctx, fleet.SettingFleetMTLSAddr)
	if err != nil || st == nil || st.Value != ":8443" {
		t.Fatalf("expected fleet_mtls_addr=:8443 in DB, got %+v err=%v", st, err)
	}

	// GET /api/v1/settings/mtls
	req = httptest.NewRequest(http.MethodGet, "/api/v1/settings/mtls", http.NoBody)
	req.Header.Set("X-Service-Token", "svc-secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /settings/mtls status=%d", rec.Code)
	}
	var mtlsResp struct {
		ConfiguredAddr string   `json:"configured_addr"`
		AllowedIPs     []string `json:"allowed_ips"`
	}
	if err = json.Unmarshal(rec.Body.Bytes(), &mtlsResp); err != nil {
		t.Fatalf("decode GET /settings/mtls: %v", err)
	}
	if mtlsResp.ConfiguredAddr != ":8443" {
		t.Fatalf("configured_addr = %q, want :8443", mtlsResp.ConfiguredAddr)
	}
	if len(mtlsResp.AllowedIPs) != 1 || mtlsResp.AllowedIPs[0] != "198.51.100.20" {
		t.Fatalf("allowed_ips = %v, want [198.51.100.20]", mtlsResp.AllowedIPs)
	}

	// 2. PATCH /api/v1/nodes/{id}/interfaces/awg0 with Stealth ACL allowed_sources
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/"+exitNode.ID+"/interfaces/awg0",
		bytes.NewBufferString(`{"allowed_sources":["198.51.100.10","203.0.113.0/24"]}`))
	patchReq.Header.Set("X-Service-Token", "svc-secret")
	patchRec := httptest.NewRecorder()
	h.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH interface ACL status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}

	// Verify DesiredState.PortACLs includes normalized CIDRs and ETag has -acl- suffix.
	updatedExit, err := db.GetNodeByID(ctx, exitNode.ID)
	if err != nil {
		t.Fatalf("GetNodeByID: %v", err)
	}
	ds, etag, err := srv.fleet.BuildDesiredState(ctx, updatedExit)
	if err != nil {
		t.Fatalf("BuildDesiredState: %v", err)
	}
	if len(ds.PortACLs) != 1 || ds.PortACLs[0].Port != 51820 || len(ds.PortACLs[0].AllowedSources) != 2 {
		t.Fatalf("unexpected PortACLs: %+v", ds.PortACLs)
	}
	if !bytes.Contains([]byte(etag), []byte("-acl-")) {
		t.Fatalf("expected -acl- suffix in ETag, got %q", etag)
	}

	// Verify subsequent adopt with nil AllowedSources does NOT wipe existing ACL.
	if err = db.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID: exitNode.ID, Name: "awg0", Protocol: domain.ProtocolAWG, Engine: domain.EngineKernel, ListenPort: 51820, IsPrimary: true,
	}); err != nil {
		t.Fatalf("re-upsert interface: %v", err)
	}
	ifaces, err := db.ListNodeInterfaces(ctx, exitNode.ID)
	if err != nil || len(ifaces) != 1 || len(ifaces[0].AllowedSources) != 2 {
		t.Fatalf("expected AllowedSources to survive adopt upsert, got %+v err=%v", ifaces, err)
	}
}

func TestListenerOverlapAndMTLSSANsIgnoreStaleNodes(t *testing.T) {
	t.Parallel()

	// Legacy serve.env 127.0.0.1:8443 vs wildcard :8443 resolves to <localIP>:8443 when host IP exists.
	loop, mtls, shifted := resolveListenerOverlap("127.0.0.1:8443", ":8443", []string{"198.51.100.5"})
	if !shifted || loop != "127.0.0.1:8443" || mtls != "198.51.100.5:8443" {
		t.Fatalf("expected scoped mTLS bind, got loop=%q mtls=%q shifted=%v", loop, mtls, shifted)
	}

	// Without local public IP (e.g. NAT VDS), loopback shifts to 127.0.0.1:8000 instead of crash-looping.
	loop2, mtls2, shifted2 := resolveListenerOverlap("127.0.0.1:8443", ":8443", nil)
	if !shifted2 || loop2 != "127.0.0.1:8000" || mtls2 != ":8443" {
		t.Fatalf("expected loopback shift to 8000, got loop=%q mtls=%q shifted=%v", loop2, mtls2, shifted2)
	}

	// Default 127.0.0.1:8000 + :8443 has no overlap.
	loop3, mtls3, shifted3 := resolveListenerOverlap("127.0.0.1:8000", ":8443", []string{"198.51.100.5"})
	if shifted3 || loop3 != "127.0.0.1:8000" || mtls3 != ":8443" {
		t.Fatalf("unexpected overlap shift: loop=%q mtls=%q shifted=%v", loop3, mtls3, shifted3)
	}

	// extractPublicIPs skips loopback/private/link-local and keeps public IPv4/IPv6.
	addrs := []net.Addr{
		&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
		&net.IPNet{IP: net.ParseIP("10.8.1.1"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("198.51.100.5"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("2001:db8::5"), Mask: net.CIDRMask(64, 128)},
	}
	pubIPs := extractPublicIPs(addrs)
	if !slices.Equal(pubIPs, []string{"198.51.100.5", "2001:db8::5"}) {
		t.Fatalf("extractPublicIPs = %v, want [198.51.100.5 2001:db8::5]", pubIPs)
	}

	// buildMTLSSANsFrom includes live local host IPs and PublicDomain, never stale restored DB IPs.
	sans := buildMTLSSANsFrom(":8443", "vpn.example.com", []string{"198.51.100.5"})
	if !slices.Contains(sans, "198.51.100.5") || !slices.Contains(sans, "vpn.example.com") || slices.Contains(sans, "203.0.113.99") {
		t.Fatalf("unexpected mTLS SANs: %v", sans)
	}
}

func TestULMPreviewAcceptsRawContent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	srv := New(&Config{ServiceToken: "svc-preview"}, db, nil, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tools/ulm-preview",
		bytes.NewBufferString(`{"name":"inline-test","content":"openai.com\n198.51.100.0/24\n"}`))
	req.Header.Set("X-Service-Token", "svc-preview")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /tools/ulm-preview raw content status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Domains int `json:"domains_count"`
		CIDRs   int `json:"cidrs_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Domains != 1 || out.CIDRs != 1 {
		t.Fatalf("expected 1 domain + 1 CIDR, got %+v", out)
	}
}
