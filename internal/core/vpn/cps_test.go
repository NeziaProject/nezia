// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"strings"
	"testing"
)

func TestGenerateCPSAllPresetsAndQUICDecryptRoundTrip(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		preset string
		sni    string
	}{
		{"quic", "cloudflare.com"},
		{"", ""},
		{"dtls", "www.google.com"},
		{"dns", "yandex.ru"},
		{"stun", ""},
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
	}

	// Verify RFC 9000 + RFC 9001 QUIC v1 Initial packet decrypts cleanly and carries the real SNI.
	sni := "vk.com"
	res, err := GenerateCPS("quic", sni)
	if err != nil {
		t.Fatalf("GenerateCPS(quic): %v", err)
	}
	hexBody := strings.TrimSuffix(strings.TrimPrefix(res.I1, "<b 0x"), ">")
	pkt, err := hex.DecodeString(hexBody)
	if err != nil {
		t.Fatalf("decode quic hex: %v", err)
	}
	if pkt[1] != 0 || pkt[2] != 0 || pkt[3] != 0 || pkt[4] != 1 {
		t.Fatalf("expected QUIC v1 version 0x00000001, got %x", pkt[1:5])
	}
	dcidLen := int(pkt[5])
	dcid := pkt[6 : 6+dcidLen]
	key, iv, hp, err := deriveQUICV1ClientInitialKeys(dcid)
	if err != nil {
		t.Fatalf("derive keys: %v", err)
	}

	// Skip SCID len (1), Token len (1), Payload len (2-byte varint >= 64).
	idx := 6 + dcidLen
	idx += 1 + int(pkt[idx]) // SCID
	idx += 1                 // Token len = 0
	if pkt[idx]&0xc0 == 0x40 {
		idx += 2
	} else {
		idx += 1
	}
	pnOffset := idx
	ciphertext := pkt[pnOffset+4:]

	// Remove RFC 9001 Header Protection.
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

	// Decrypt AEAD AES-128-GCM.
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

	// Verify vpn:// URI with generated QUIC I1 still fits inside a single QR code.
	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	hpk, _ := GenerateSymmetricKey()
	params := &AWGParams{
		EndpointHost:        "198.51.100.10",
		ListenPort:          41234,
		ServerPublicKey:     kp.PublicKey,
		SubnetPrefix:        "10.8.1",
		HeaderProtectionKey: hpk,
		Jc:                  "6",
		Jmin:                "10",
		Jmax:                "50",
		S1:                  "12",
		S2:                  "12",
		S3:                  "12",
		S4:                  "12",
		H1:                  "1",
		H2:                  "2",
		H3:                  "3",
		H4:                  "4",
		I1:                  res.I1,
	}
	conf, err := RenderClientConf(params, kp.PrivateKey, "", "10.8.1.2/32", false)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	uri, err := BuildAmneziaVPNURI(params, conf, kp.PrivateKey, "", "10.8.1.2/32", "Test")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI: %v", err)
	}
	if len(uri) > MaxSingleQRBytes {
		t.Fatalf("vpn:// URI with QUIC I1 exceeds single QR limit: %d > %d", len(uri), MaxSingleQRBytes)
	}
}

func TestRandomAWGPortAvoidsUsed(t *testing.T) {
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
	plan, err := BuildAWG31UpgradePlan("parallel", "awg-31", 0, "10.9.31", "")
	if err != nil {
		t.Fatalf("BuildAWG31UpgradePlan: %v", err)
	}
	if plan.ListenPort < RandomAWGPortMin || plan.ListenPort > RandomAWGPortMax {
		t.Fatalf("expected random port in [%d, %d], got %d", RandomAWGPortMin, RandomAWGPortMax, plan.ListenPort)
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
