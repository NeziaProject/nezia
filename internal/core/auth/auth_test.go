// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestArgon2idHashAndVerify(t *testing.T) {
	t.Parallel()

	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}

	hash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected PHC prefix: %s", hash)
	}

	ok, err := VerifyPassword("correct-horse-battery", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword valid failed: ok=%v err=%v", ok, err)
	}

	ok, err = VerifyPassword("wrong-password-value", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword wrong should be false: ok=%v err=%v", ok, err)
	}

	if _, err := VerifyPassword("anything", "$bcrypt$invalid"); err == nil {
		t.Fatal("expected error for malformed hash")
	}
}

func TestSealerRoundtripAndTamperDetection(t *testing.T) {
	t.Parallel()

	key, err := GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	sealer, err := NewSealer(key)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}

	sealed1, err := sealer.Seal("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	sealed2, err := sealer.Seal("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("Seal 2: %v", err)
	}
	if sealed1 == sealed2 {
		t.Fatal("fresh nonces must produce distinct ciphertexts")
	}

	got, err := sealer.Open(sealed1)
	if err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("Open mismatch: got=%q err=%v", got, err)
	}

	if _, err := sealer.Open(sealed1 + "A"); err == nil {
		t.Fatal("expected error on tampered ciphertext")
	}

	otherKey, _ := GenerateMasterKey()
	otherSealer, _ := NewSealer(otherKey)
	if _, err := otherSealer.Open(sealed1); err == nil {
		t.Fatal("expected error when opening with wrong key")
	}
}

func TestTOTPRFC6238AndSkew(t *testing.T) {
	t.Parallel()

	// RFC 6238 Appendix B test vector: secret = "12345678901234567890" at T=59 => 287082 (6-digit)
	rfcSecret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	code, err := ComputeTOTP(rfcSecret, time.Unix(59, 0))
	if err != nil {
		t.Fatalf("ComputeTOTP: %v", err)
	}
	if code != "287082" {
		t.Fatalf("RFC 6238 vector mismatch: got %s want 287082", code)
	}

	if !VerifyTOTP(rfcSecret, "287082", time.Unix(59, 0)) {
		t.Fatal("exact TOTP step failed")
	}
	if !VerifyTOTP(rfcSecret, "287082", time.Unix(89, 0)) {
		t.Fatal("+1 skew step failed")
	}
	if VerifyTOTP(rfcSecret, "287082", time.Unix(150, 0)) {
		t.Fatal("expired TOTP step unexpectedly verified")
	}

	uri := OTPAuthURI("Nezia", "admin", rfcSecret)
	if !strings.HasPrefix(uri, "otpauth://totp/Nezia:admin?") || !strings.Contains(uri, "secret="+rfcSecret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}
}

func TestTokensAndConstantTime(t *testing.T) {
	t.Parallel()

	tok, err := RandomToken(32)
	if err != nil || len(tok) < 40 {
		t.Fatalf("RandomToken: tok=%q err=%v", tok, err)
	}
	h := HashToken(tok)
	if len(h) != 64 {
		t.Fatalf("expected 64-char sha256 hex, got %d", len(h))
	}
	if !EqualConstantTime(h, HashToken(tok)) || EqualConstantTime(h, "deadbeef") {
		t.Fatal("EqualConstantTime failed")
	}
}
