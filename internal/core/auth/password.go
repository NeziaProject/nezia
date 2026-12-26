// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package auth implements Argon2id password hashing, AES-256-GCM secret sealing,
// RFC 6238 TOTP verification, and constant-time token helpers.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemoryKB  uint32 = 65536 // 64 MiB (OWASP baseline)
	argonTime      uint32 = 3
	argonThreads   uint8  = 2
	argonKeyLen    uint32 = 32
	argonSaltBytes        = 16
	minPasswordLen        = 10
)

// ErrInvalidHash indicates a malformed PHC Argon2id string.
var ErrInvalidHash = errors.New("invalid argon2id hash format")

// HashPassword hashes plain with Argon2id and encodes it in standard PHC format
// compatible with Nezia v1 (argon2-cffi) hashes for zero-reset migration.
func HashPassword(plain string) (string, error) {
	if len(plain) < minPasswordLen {
		return "", fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	salt := make([]byte, argonSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey([]byte(plain), salt, argonTime, argonMemoryKB, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemoryKB,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies plain against a PHC-encoded Argon2id hash in constant time.
func VerifyPassword(plain, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, ErrInvalidHash
	}
	mem, iter, threads, err := parseArgonParams(parts[3])
	if err != nil {
		return false, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, ErrInvalidHash
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) == 0 || len(expected) > 1024 {
		return false, ErrInvalidHash
	}
	derived := argon2.IDKey([]byte(plain), salt, iter, mem, threads, uint32(len(expected))) //nolint:gosec // length bounded to <= 1024 above
	return subtle.ConstantTimeCompare(derived, expected) == 1, nil
}

func parseArgonParams(raw string) (mem, iter uint32, threads uint8, err error) {
	for kv := range strings.SplitSeq(raw, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return 0, 0, 0, ErrInvalidHash
		}
		n, convErr := strconv.ParseUint(v, 10, 32)
		if convErr != nil || n == 0 {
			return 0, 0, 0, ErrInvalidHash
		}
		switch k {
		case "m":
			mem = uint32(n)
		case "t":
			iter = uint32(n)
		case "p":
			if n > 255 {
				return 0, 0, 0, ErrInvalidHash
			}
			threads = uint8(n)
		default:
			return 0, 0, 0, ErrInvalidHash
		}
	}
	if mem == 0 || iter == 0 || threads == 0 {
		return 0, 0, 0, ErrInvalidHash
	}
	return mem, iter, threads, nil
}
