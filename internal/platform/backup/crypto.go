// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package backup builds, encrypts, verifies, and restores portable full
// Control Plane bundles (SQLite WAL snapshot + master.key + PKI + SHA-256 manifest).
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

var (
	encMagic = []byte("NZBK1")
	// ErrPassphraseRequired indicates an encrypted backup bundle without a passphrase.
	ErrPassphraseRequired = errors.New("backup is encrypted: passphrase required")
	// ErrDecryptFailed indicates an invalid passphrase or tampered ciphertext.
	ErrDecryptFailed = errors.New("decrypt backup failed: wrong passphrase or corrupted archive")
)

const (
	encSaltLen  = 16
	encNonceLen = 12
	argonTime   = 3
	argonMemory = 64 * 1024 // 64 MiB
	argonPar    = 1
	aesKeyLen   = 32
)

// IsEncrypted reports whether blob starts with the NZBK1 encrypted bundle header.
func IsEncrypted(blob []byte) bool {
	return len(blob) >= len(encMagic) && bytes.Equal(blob[:len(encMagic)], encMagic)
}

// EncryptBundle wraps a plaintext .tar.gz bundle in Argon2id + AES-256-GCM.
func EncryptBundle(plain []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("passphrase must not be empty")
	}
	salt := make([]byte, encSaltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonPar, aesKeyLen)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	nonce := make([]byte, encNonceLen)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	header := make([]byte, 0, len(encMagic)+encSaltLen+encNonceLen)
	header = append(header, encMagic...)
	header = append(header, salt...)
	header = append(header, nonce...)
	ciphertext := gcm.Seal(nil, nonce, plain, header)

	out := make([]byte, 0, len(header)+len(ciphertext))
	out = append(out, header...)
	out = append(out, ciphertext...)
	return out, nil
}

// DecryptBundle authenticates and decrypts an NZBK1 bundle using passphrase.
func DecryptBundle(blob []byte, passphrase string) ([]byte, error) {
	if !IsEncrypted(blob) {
		return blob, nil
	}
	if passphrase == "" {
		return nil, ErrPassphraseRequired
	}
	hdrLen := len(encMagic) + encSaltLen + encNonceLen
	if len(blob) <= hdrLen {
		return nil, ErrDecryptFailed
	}
	salt := blob[len(encMagic) : len(encMagic)+encSaltLen]
	nonce := blob[len(encMagic)+encSaltLen : hdrLen]
	header := blob[:hdrLen]
	ciphertext := blob[hdrLen:]

	key := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonPar, aesKeyLen)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, header)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
}
