// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package vpn implements pure-domain VPN cryptography, AmneziaWG 3.1+ Mode A
// config/URI rendering, Cascade relay transformations, IPAM, and Xray client models.
package vpn

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/crypto/curve25519"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// KeyPair holds a WireGuard/AmneziaWG X25519 key pair in Base64 encoding.
type KeyPair struct {
	PrivateKey string
	PublicKey  string
}

// GenerateKeyPair generates a Curve25519 key pair compatible with WireGuard/AmneziaWG.
func GenerateKeyPair() (KeyPair, error) {
	var priv [32]byte
	if _, err := rand.Read(priv[:]); err != nil {
		return KeyPair{}, fmt.Errorf("generate x25519 private key: %w", err)
	}
	// RFC 7748 clamping required by WireGuard / AmneziaWG.
	priv[0] &= 248
	priv[31] = (priv[31] & 127) | 64

	pub, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		return KeyPair{}, fmt.Errorf("derive x25519 public key: %w", err)
	}
	return KeyPair{
		PrivateKey: base64.StdEncoding.EncodeToString(priv[:]),
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
	}, nil
}

// GenerateSymmetricKey generates a 32-byte Base64 key (PresharedKey or HeaderProtectionKey).
func GenerateSymmetricKey() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate symmetric key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buf[:]), nil
}

// SanitizeWGValue rejects newlines, NUL bytes, or INI section brackets to prevent config injection.
func SanitizeWGValue(key, val string) (string, error) {
	clean := strings.TrimSpace(val)
	if strings.ContainsAny(clean, "\r\n\x00[]") {
		return "", fmt.Errorf("%w: unsafe characters in %s", domain.ErrInvalidInput, key)
	}
	return clean, nil
}

// AllocateClientIP picks the lowest unused /32 host IP in <subnetPrefix>.2..254.
func AllocateClientIP(subnetPrefix string, usedAllowedIPs []string) (string, error) {
	prefix := strings.TrimSuffix(strings.TrimSpace(subnetPrefix), ".")
	if _, err := netip.ParseAddr(prefix + ".1"); err != nil {
		return "", fmt.Errorf("%w: invalid subnet prefix %q", domain.ErrInvalidInput, subnetPrefix)
	}

	occupied := make(map[string]struct{}, len(usedAllowedIPs))
	for _, entry := range usedAllowedIPs {
		for _, part := range strings.Split(entry, ",") {
			ipStr := strings.TrimSpace(strings.SplitN(strings.TrimSpace(part), "/", 2)[0])
			if ipStr != "" {
				occupied[ipStr] = struct{}{}
			}
		}
	}

	for host := 2; host <= 254; host++ {
		candidate := fmt.Sprintf("%s.%d", prefix, host)
		if _, taken := occupied[candidate]; !taken {
			return candidate + "/32", nil
		}
	}
	return "", domain.ErrExhaustedIPs
}

// ValidateRoutedCIDRs parses and normalizes comma-separated IPv4 CIDRs for router S2S peers.
func ValidateRoutedCIDRs(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parts := strings.Split(trimmed, ",")
	normalized := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" {
			continue
		}
		pfx, err := netip.ParsePrefix(s)
		if err != nil || !pfx.Addr().Is4() || pfx.Bits() < 8 || pfx.Bits() > 32 {
			return "", fmt.Errorf("%w: invalid routed IPv4 CIDR %q", domain.ErrInvalidInput, s)
		}
		normalized = append(normalized, pfx.Masked().String())
	}
	return strings.Join(normalized, ", "), nil
}
