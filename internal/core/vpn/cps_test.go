// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestGenerateCPSAllPresets(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		preset   string
		sni      string
		wantWarn bool
	}{
		{"quic", "cloudflare.com", false},
		{"", "", false},
		{"dtls", "www.apple.com", false},
		{"dns", "yandex.ru", true},
		{"stun", "", false},
	} {
		res, err := GenerateCPS(tc.preset, tc.sni)
		if err != nil {
			t.Fatalf("GenerateCPS(%q, %q): %v", tc.preset, tc.sni, err)
		}
		if _, err := ValidateI1Signature(res.I1); err != nil {
			t.Fatalf("ValidateI1Signature(%s): %v", res.Preset, err)
		}
		if res.Bytes < 20 {
			t.Fatalf("preset=%s: expected >= 20 bytes, got %d", res.Preset, res.Bytes)
		}
		if tc.wantWarn && res.Warning == "" {
			t.Fatalf("expected Russian SNI warning for %q", tc.sni)
		}
		if !tc.wantWarn && res.Warning != "" {
			t.Fatalf("unexpected warning for %q: %s", tc.sni, res.Warning)
		}
		if tc.sni == "" && tc.preset != "stun" && !slices.Contains(DefaultCPSSNIPool, res.SNI) {
			t.Fatalf("default SNI %q not from neutral DefaultCPSSNIPool", res.SNI)
		}
	}
}

func TestQUICInitialDecryptRoundTrip(t *testing.T) {
	t.Parallel()
	// Verify RFC 9000 §14.1 (1200..1248 B), §7.3 (SCID == initial_scid), and RFC 9001 Initial decrypt.
	sni := "cloudflare.com"
	res, err := GenerateCPS("quic", sni)
	if err != nil {
		t.Fatalf("GenerateCPS(quic): %v", err)
	}
	if res.Bytes < QUICInitialMinBytes || res.Bytes > QUICInitialMaxBytes {
		t.Fatalf("RFC 9000 §14.1 violation: QUIC Initial bytes=%d, want [%d..%d]", res.Bytes, QUICInitialMinBytes, QUICInitialMaxBytes)
	}
	hexBody := strings.TrimSuffix(strings.TrimPrefix(res.I1, "<b 0x"), ">")
	pkt, err := hex.DecodeString(hexBody)
	if err != nil {
		t.Fatalf("decode quic hex: %v", err)
	}
	if len(pkt) != res.Bytes {
		t.Fatalf("decoded pkt len=%d != res.Bytes=%d", len(pkt), res.Bytes)
	}
	if pkt[1] != 0 || pkt[2] != 0 || pkt[3] != 0 || pkt[4] != 1 {
		t.Fatalf("expected QUIC v1 version 0x00000001, got %x", pkt[1:5])
	}
	dcidLen := int(pkt[5])
	dcid := pkt[6 : 6+dcidLen]
	scidPos := 6 + dcidLen
	scidLen := int(pkt[scidPos])
	if scidLen != 8 {
		t.Fatalf("expected 8-byte SCID for RFC 9000 §7.3 consistency, got %d", scidLen)
	}
	scid := pkt[scidPos+1 : scidPos+1+scidLen]

	key, iv, hp, err := deriveQUICV1ClientInitialKeys(dcid)
	if err != nil {
		t.Fatalf("derive keys: %v", err)
	}

	idx := scidPos + 1 + scidLen + 1 // skip SCID + Token len = 0
	if pkt[idx]&0xc0 == 0x40 {
		idx += 2
	} else {
		idx += 1
	}
	pnOffset := idx
	ciphertext := pkt[pnOffset+4:]

	hpBlock, err := aes.NewCipher(hp)
	if err != nil {
		t.Fatalf("hp aes: %v", err)
	}
	mask := make([]byte, 16)
	hpBlock.Encrypt(mask, ciphertext[:16])
	unprotHdr := append([]byte(nil), pkt[:pnOffset+4]...)
	unprotHdr[0] ^= mask[0] & 0x0f
	if unprotHdr[0] != 0xc3 {
		t.Fatalf("expected unprotected first byte 0xc3, got 0x%02x", unprotHdr[0])
	}
	for i := range 4 {
		unprotHdr[pnOffset+i] ^= mask[1+i]
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	nonce := append([]byte(nil), iv...)
	for i := range 4 {
		nonce[8+i] ^= unprotHdr[pnOffset+i]
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, unprotHdr)
	if err != nil {
		t.Fatalf("QUIC Initial AES-128-GCM decrypt failed: %v", err)
	}
	if plain[0] != 0x06 {
		t.Fatalf("expected QUIC CRYPTO frame 0x06, got 0x%02x", plain[0])
	}
	if !bytes.Contains(plain, []byte(sni)) {
		t.Fatalf("decrypted QUIC Initial payload missing SNI %q", sni)
	}
	// Verify ALPN h3 (0x0010 0x0005 0x0003 0x02 'h' '3'), psk_key_exchange_modes (0x002d), and matching SCID.
	if !bytes.Contains(plain, []byte{0x00, 0x10, 0x00, 0x05, 0x00, 0x03, 0x02, 'h', '3'}) {
		t.Fatal("decrypted QUIC ClientHello missing ALPN h3 extension")
	}
	if !bytes.Contains(plain, []byte{0x00, 0x2d, 0x00, 0x02, 0x01, 0x01}) {
		t.Fatal("decrypted QUIC ClientHello missing psk_key_exchange_modes extension")
	}
	if !bytes.Contains(plain, append([]byte{0x0f, 0x08}, scid...)) {
		t.Fatal("decrypted QUIC transport_parameters missing initial_source_connection_id matching header SCID")
	}
	if plain[len(plain)-1] != 0x00 {
		t.Fatal("expected trailing QUIC PADDING frames (0x00)")
	}
}

func TestHardenedPlanClientConfAndQRSize(t *testing.T) {
	t.Parallel()
	// Verify vpn:// URI round-trip with full 1200+ B QUIC I1 (fits 2-part Multi-QR) and DTLS fits single QR.
	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	plan443, err := BuildAWG31Plan(&AWG31PlanOptions{Mode: "parallel", Engine: "kernel", InterfaceName: "awg0", ListenPort: 443, SubnetPrefix: "10.8.1"})
	if err != nil {
		t.Fatalf("BuildAWG31Plan(443): %v", err)
	}
	params := AWGParamsFromPlan(plan443, "198.51.100.10", kp.PublicKey)
	conf, err := RenderClientConf(params, kp.PrivateKey, "", "10.8.1.2/32", false)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	if !strings.Contains(conf, "MTU = 1340") || !strings.Contains(conf, "ContentPaddingAddition = ") || !strings.Contains(conf, "I2 = ") {
		t.Fatalf("rendered client conf missing hardened AWG 3.1 params:\n%s", conf)
	}
	uri, err := BuildAmneziaVPNURI(params, conf, kp.PrivateKey, "", "10.8.1.2/32", "Test")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI: %v", err)
	}
	if _, dErr := DecodeAmneziaVPNURI(uri); dErr != nil {
		t.Fatalf("DecodeAmneziaVPNURI(quic): %v", dErr)
	}
	if len(uri) > MaxSingleQRBytes*2 {
		t.Fatalf("vpn:// URI with 1200+ B QUIC I1 too large for 2-part QR: %d", len(uri))
	}

	dtlsPlan, err := BuildAWG31Plan(&AWG31PlanOptions{Mode: "parallel", Engine: "kernel", InterfaceName: "awg0", ListenPort: 41234, SubnetPrefix: "10.8.1"})
	if err != nil {
		t.Fatalf("BuildAWG31Plan(random): %v", err)
	}
	dtlsParams := AWGParamsFromPlan(dtlsPlan, "198.51.100.10", kp.PublicKey)
	dtlsConf, err := RenderClientConf(dtlsParams, kp.PrivateKey, "", "10.8.1.2/32", false)
	if err != nil {
		t.Fatalf("RenderClientConf(dtls): %v", err)
	}
	dtlsURI, err := BuildAmneziaVPNURI(dtlsParams, dtlsConf, kp.PrivateKey, "", "10.8.1.2/32", "TestDTLS")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI(dtls): %v", err)
	}
	if len(dtlsURI) > MaxSingleQRBytes {
		t.Fatalf("vpn:// URI with DTLS I1 exceeds single QR limit: %d > %d", len(dtlsURI), MaxSingleQRBytes)
	}
	// P2-1: DTLS I1 must contain a >= 100-byte (200 hex chars) static block so `nezia doctor` stays optimal.
	if parts := strings.Split(dtlsPlan.I1, "<b 0x"); len(parts) < 3 || len(strings.TrimSuffix(parts[2], ">")) < 200 {
		t.Fatalf("DTLS I1 static tail < 100 bytes (would trigger nezia doctor warning): %s", dtlsPlan.I1)
	}
}

func TestRandomAWGPortAndHardenedPlanDefaults(t *testing.T) {
	t.Parallel()
	used := []int{30000, 44820, 51820}
	for range 32 {
		p := RandomAWGPort(used)
		if p < RandomAWGPortMin || p > RandomAWGPortMax {
			t.Fatalf("port %d out of [%d, %d]", p, RandomAWGPortMin, RandomAWGPortMax)
		}
		for _, u := range used {
			if p == u {
				t.Fatalf("RandomAWGPort returned excluded port %d", u)
			}
		}
	}

	planA, err := BuildAWG31UpgradePlan("parallel", "awg-31", 0, "10.9.31", "")
	if err != nil {
		t.Fatalf("BuildAWG31UpgradePlan: %v", err)
	}
	if planA.ListenPort < RandomAWGPortMin || planA.ListenPort > RandomAWGPortMax {
		t.Fatalf("expected random port in [%d, %d], got %d", RandomAWGPortMin, RandomAWGPortMax, planA.ListenPort)
	}
	// High random port with auto/empty I1 must generate DTLS (starts with 0x16fefd), NOT non-443 QUIC.
	if !strings.HasPrefix(planA.I1, "<b 0x16fefd") {
		t.Fatalf("expected DTLS I1 for random high port %d, got %.32s", planA.ListenPort, planA.I1)
	}
	// Port 443 must be accepted and generate RFC 9000 QUIC Initial (>= 1200 B).
	plan443, err := BuildAWG31UpgradePlan("parallel", "awg0", 443, "10.8.1", "auto")
	if err != nil {
		t.Fatalf("BuildAWG31UpgradePlan(443): %v", err)
	}
	if plan443.ListenPort != 443 || !strings.HasPrefix(plan443.I1, "<b 0xc") {
		t.Fatalf("expected QUIC I1 on port 443, got port=%d i1=%.24s", plan443.ListenPort, plan443.I1)
	}
	// Verify randomized per-node AWG 3.1 bounds and single-source-of-truth script rendering (H-02, H-07).
	for _, pl := range []*AWG31UpgradePlan{planA, plan443} {
		jc, _ := strconv.Atoi(pl.Params["Jc"])
		jmin, _ := strconv.Atoi(pl.Params["Jmin"])
		jmax, _ := strconv.Atoi(pl.Params["Jmax"])
		s1, _ := strconv.Atoi(pl.Params["S1"])
		if jc < 4 || jc > 8 || jmin < 16 || jmin > 64 || jmax < 160 || jmax > 640 || s1 < 16 || s1 > 56 {
			t.Fatalf("randomized params out of bounds: %+v", pl.Params)
		}
		if pl.Params["S1"] != pl.Params["S2"] || pl.Params["S2"] != pl.Params["S3"] || pl.Params["S3"] != pl.Params["S4"] {
			t.Fatalf("S1..S4 must be equal for RandomTrailers=on: %+v", pl.Params)
		}
		for _, k := range []string{"ContentPaddingAddition", "I2", "I3", "I4", "I5"} {
			if pl.Params[k] == "" {
				t.Fatalf("missing required hardened param %s", k)
			}
			if !strings.Contains(pl.Script, k+" = "+pl.Params[k]) {
				t.Fatalf("script missing rendered %s = %s", k, pl.Params[k])
			}
		}
		for _, want := range []string{"MTU = 1340", "99-nezia-forward.conf", "maxseg size set rt mtu", "meta mark set 0x4e5a"} {
			if !strings.Contains(pl.Script, want) {
				t.Fatalf("script missing H-07/H-08 hardening element %q", want)
			}
		}
	}
}

func TestGenerateCPSRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	if _, err := GenerateCPS("bogus", "example.com"); err == nil {
		t.Fatal("expected error for unknown preset")
	}
	if _, err := GenerateCPS("quic", "bad host\nname"); err == nil {
		t.Fatal("expected error for invalid SNI")
	}
	if !IsRussianSNI("vk.com") || !IsRussianSNI("sub.yandex.ru") || !IsRussianSNI("ya.ru") || IsRussianSNI("cloudflare.com") {
		t.Fatal("IsRussianSNI classification mismatch")
	}
}

func TestBuildAWG31PlanUserspaceAndKernelUpgrade(t *testing.T) {
	t.Parallel()
	uPlan, err := BuildAWG31Plan(&AWG31PlanOptions{
		Mode:          "parallel",
		Engine:        "userspace",
		InterfaceName: "awg0",
		SubnetPrefix:  "10.8.1",
	})
	if err != nil {
		t.Fatalf("userspace BuildAWG31Plan: %v", err)
	}
	if uPlan.Engine != "userspace" || !strings.Contains(uPlan.Script, "WG_QUICK_USERSPACE_IMPLEMENTATION=amneziawg-go") {
		t.Fatalf("expected userspace drop-in in script, got engine=%s", uPlan.Engine)
	}
	if !strings.Contains(uPlan.Script, PinnedAWGGoRef) || !strings.Contains(uPlan.Script, "sha256sum -c -") {
		t.Fatal("userspace script must pin amneziawg-go ref and verify Go tarball SHA-256")
	}
	if strings.Contains(uPlan.Script, "linux-headers") {
		t.Fatal("userspace script must not require linux-headers")
	}

	kPlan, err := BuildAWG31Plan(&AWG31PlanOptions{
		Mode:                   "parallel",
		Engine:                 "kernel",
		InterfaceName:          "awg0",
		SubnetPrefix:           "10.8.1",
		UpgradeKernelAndReboot: true,
	})
	if err != nil {
		t.Fatalf("kernel upgrade BuildAWG31Plan: %v", err)
	}
	if !strings.Contains(kPlan.Script, "NEZIA_REBOOT_REQUIRED") || !strings.Contains(kPlan.Script, "exit 76") {
		t.Fatal("kernel upgrade script must emit NEZIA_REBOOT_REQUIRED and exit 76")
	}
}

func TestDTLSAllDefaultSNIsExceed100Bytes(t *testing.T) {
	t.Parallel()
	candidates := append(append([]string(nil), DefaultCPSSNIPool...), "a.co", "cdn.jsdelivr.net")
	for _, sni := range candidates {
		res, err := GenerateCPS("dtls", sni)
		if err != nil {
			t.Fatalf("GenerateCPS(dtls, %q): %v", sni, err)
		}
		parts := strings.Split(res.I1, "<b 0x")
		if len(parts) < 3 {
			t.Fatalf("DTLS I1 for %q missing head/tail blocks: %s", sni, res.I1)
		}
		tailHex := strings.TrimSuffix(parts[2], ">")
		if len(tailHex)/2 < 100 {
			t.Fatalf("DTLS I1 static tail for %q is %d bytes (< 100 B audit threshold)", sni, len(tailHex)/2)
		}
	}
}
