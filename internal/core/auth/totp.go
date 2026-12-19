// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP standard uses HMAC-SHA1 for authenticator app compatibility
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriodSec = 30
	totpDigits    = 6
	totpSkewSteps = 1
	totpSecretLen = 20
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret generates a 160-bit Base32-encoded TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, totpSecretLen)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate totp secret: %w", err)
	}
	return base32NoPad.EncodeToString(buf), nil
}

// OTPAuthURI builds a standard otpauth://totp/... provisioning URI for authenticator apps.
func OTPAuthURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", strings.ToUpper(strings.TrimRight(strings.TrimSpace(secret), "=")))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// ComputeTOTP computes the 6-digit RFC 6238 TOTP code for secret at timestamp t.
func ComputeTOTP(secret string, t time.Time) (string, error) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimRight(strings.TrimSpace(secret), "="), " ", ""))
	key, err := base32NoPad.DecodeString(clean)
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("decode totp secret: %w", err)
	}
	step := uint64(t.Unix() / totpPeriodSec) //nolint:gosec // t.Unix() >= 0 for modern timestamps
	return hotp(key, step), nil
}

// VerifyTOTP checks code against secret at now with a ±1 step (30s) clock skew window.
func VerifyTOTP(secret, code string, now time.Time) bool {
	trimmed := strings.TrimSpace(code)
	if len(trimmed) != totpDigits {
		return false
	}
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimRight(strings.TrimSpace(secret), "="), " ", ""))
	key, err := base32NoPad.DecodeString(clean)
	if err != nil || len(key) == 0 {
		return false
	}
	baseStep := now.Unix() / totpPeriodSec
	matched := 0
	for delta := int64(-totpSkewSteps); delta <= totpSkewSteps; delta++ {
		s := baseStep + delta
		if s < 0 {
			continue
		}
		candidate := hotp(key, uint64(s))
		matched |= subtle.ConstantTimeCompare([]byte(trimmed), []byte(candidate))
	}
	return matched == 1
}

func hotp(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", binCode%1_000_000)
}
