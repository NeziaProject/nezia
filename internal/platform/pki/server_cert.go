// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pki

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const serverCertRenewMargin = 30 * 24 * time.Hour

// EnsureServerCert loads a persisted server leaf certificate from Dir when it is
// signed by the current CA, covers every requested SAN, and has >30d validity left.
// Otherwise it issues and persists a fresh certificate so browser trust survives restarts.
func (m *Manager) EnsureServerCert(name string, sans []string) (*Bundle, error) {
	caCert, caKey, _, err := m.EnsureCA()
	if err != nil {
		return nil, err
	}
	base := sanitizeCertName(name)
	certPath := filepath.Join(m.Dir, base+".crt")
	keyPath := filepath.Join(m.Dir, base+".key")

	if cPEM, cErr := os.ReadFile(certPath); cErr == nil {
		if kPEM, kErr := os.ReadFile(keyPath); kErr == nil {
			if cert, _, pErr := parsePair(cPEM, kPEM); pErr == nil &&
				certMatchesRequirements(cert, caCert, sans, time.Now().UTC()) {
				sum := sha256.Sum256(cert.Raw)
				return &Bundle{
					CertPEM:     cPEM,
					KeyPEM:      kPEM,
					Fingerprint: hex.EncodeToString(sum[:]),
				}, nil
			}
		}
	}

	b, err := issueSigned(caCert, caKey, "node-"+randomHex6(), sans, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(certPath, b.CertPEM, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, b.KeyPEM, 0o600); err != nil {
		return nil, err
	}
	return b, nil
}

func certMatchesRequirements(cert, caCert *x509.Certificate, sans []string, now time.Time) bool {
	if cert == nil || caCert == nil {
		return false
	}
	if now.Before(cert.NotBefore) || cert.NotAfter.Sub(now) < serverCertRenewMargin {
		return false
	}
	if err := cert.CheckSignatureFrom(caCert); err != nil {
		return false
	}
	for _, raw := range sans {
		san := strings.TrimSpace(raw)
		if san == "" {
			continue
		}
		if ip := net.ParseIP(san); ip != nil {
			matched := slices.ContainsFunc(cert.IPAddresses, func(existing net.IP) bool {
				return existing.Equal(ip)
			})
			if !matched {
				return false
			}
		} else if !slices.Contains(cert.DNSNames, san) {
			return false
		}
	}
	return true
}

func sanitizeCertName(name string) string {
	var sb strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		}
	}
	if sb.Len() == 0 {
		return "server"
	}
	out := sb.String()
	if strings.EqualFold(out, "ca") {
		return "server-ca"
	}
	return out
}
