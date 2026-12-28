// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package pki manages the built-in ECDSA P-256 Certificate Authority for
// VPN-First internal HTTPS and On-Demand Fleet TLS 1.3 mTLS (:8443) without Caddy.
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Bundle holds PEM-encoded certificate, private key, and SHA-256 leaf fingerprint.
type Bundle struct {
	CertPEM     []byte
	KeyPEM      []byte
	Fingerprint string
}

// Manager persists and issues ECDSA P-256 CA, server, and mTLS client certificates.
type Manager struct {
	Dir string
}

// EnsureCA loads or creates the internal Nezia ECDSA P-256 Root CA in Dir.
// Fail-closed: if either ca.crt or ca.key exists (or cannot be read), it refuses to overwrite (H-28).
func (m *Manager) EnsureCA() (cert *x509.Certificate, key *ecdsa.PrivateKey, certPEM []byte, err error) {
	caCertPath := filepath.Join(m.Dir, "ca.crt")
	caKeyPath := filepath.Join(m.Dir, "ca.key")
	cPEM, cErr := os.ReadFile(caCertPath) //nolint:gosec // controlled PKI directory
	kPEM, kErr := os.ReadFile(caKeyPath)  //nolint:gosec // controlled PKI directory
	if cErr == nil && kErr == nil {
		c, k, pErr := parsePair(cPEM, kPEM)
		if pErr != nil {
			return nil, nil, nil, fmt.Errorf("corrupted Root CA in %s (refusing to overwrite): %w", m.Dir, pErr)
		}
		return c, k, cPEM, nil
	}
	if !errors.Is(cErr, os.ErrNotExist) || !errors.Is(kErr, os.ErrNotExist) {
		return nil, nil, nil, fmt.Errorf("incomplete or unreadable Root CA in %s (refusing to overwrite): cert=%w key=%w", m.Dir, cErr, kErr)
	}

	if err = os.MkdirAll(m.Dir, 0o700); err != nil {
		return nil, nil, nil, fmt.Errorf("create pki dir: %w", err)
	}
	key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("generate ca key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, nil, err
	}
	now := time.Now().UTC()
	caHex := randomHex6()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Root CA " + caHex, Organization: []string{"Internal Services"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create ca cert: %w", err)
	}
	cert, err = x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if writeErr := writeFileExclusive(caCertPath, certPEM, 0o644); writeErr != nil {
		return nil, nil, nil, writeErr
	}
	if writeErr := writeFileExclusive(caKeyPath, keyPEM, 0o600); writeErr != nil {
		_ = os.Remove(caCertPath)
		return nil, nil, nil, writeErr
	}
	return cert, key, certPEM, nil
}

func writeFileExclusive(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // fail-closed PKI write
	if err != nil {
		return err
	}
	if _, wErr := f.Write(data); wErr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return wErr
	}
	return f.Close()
}

// IssueServerCert issues a neutral TLS server certificate for the given IP/DNS SANs.
func (m *Manager) IssueServerCert(_ string, sans []string) (*Bundle, error) {
	caCert, caKey, _, err := m.EnsureCA()
	if err != nil {
		return nil, err
	}
	return issueSigned(caCert, caKey, "node-"+randomHex6(), sans, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
}

// IssueClientCert issues a neutral Fleet mTLS client certificate (no brand or node-name leakage).
func (m *Manager) IssueClientCert(_ string) (*Bundle, error) {
	caCert, caKey, _, err := m.EnsureCA()
	if err != nil {
		return nil, err
	}
	return issueSigned(caCert, caKey, "agent-"+randomHex6(), nil, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
}

// ServerTLSConfig builds a hardened TLS 1.3 tls.Config (optional strict mTLS client verification).
func (m *Manager) ServerTLSConfig(name string, sans []string, requireClientCert bool) (*tls.Config, string, error) {
	_, _, caPEM, err := m.EnsureCA()
	if err != nil {
		return nil, "", err
	}
	b, err := m.EnsureServerCert(name, sans)
	if err != nil {
		return nil, "", err
	}
	cert, err := tls.X509KeyPair(b.CertPEM, b.KeyPEM)
	if err != nil {
		return nil, "", err
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}
	if requireClientCert {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(caPEM)
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return cfg, b.Fingerprint, nil
}

func issueSigned(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, cn string, sans []string, usage []x509.ExtKeyUsage) (*Bundle, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate leaf key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"Internal Services"}},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.AddDate(3, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  usage,
	}
	for _, san := range sans {
		if ip := net.ParseIP(san); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else if san != "" {
			tmpl.DNSNames = append(tmpl.DNSNames, san)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("sign cert %s: %w", cn, err)
	}
	sum := sha256.Sum256(der)
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	return &Bundle{
		CertPEM:     pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:      pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}

func parsePair(certPEM, keyPEM []byte) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cb, _ := pem.Decode(certPEM)
	kb, _ := pem.Decode(keyPEM)
	if cb == nil || kb == nil {
		return nil, nil, errors.New("invalid PEM block")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func randomHex6() string {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "000000"
	}
	return hex.EncodeToString(b)
}
