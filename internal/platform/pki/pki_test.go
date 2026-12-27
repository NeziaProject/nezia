// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pki

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
)

func TestPKICAIssueAndMTLSConfig(t *testing.T) {
	t.Parallel()

	mgr := &Manager{Dir: t.TempDir()}
	ca1, _, caPEM, err := mgr.EnsureCA()
	if err != nil || !ca1.IsCA || len(caPEM) == 0 {
		t.Fatalf("EnsureCA 1: %v", err)
	}
	assertNoBrandLeak := func(label string, cert *x509.Certificate) {
		t.Helper()
		for _, field := range []string{cert.Subject.String(), cert.Issuer.String()} {
			if strings.Contains(strings.ToLower(field), "nezia") {
				t.Fatalf("%s leaks brand in X.509 DN: %s", label, field)
			}
		}
		if len(cert.Subject.Organization) == 0 || cert.Subject.Organization[0] != "Internal Services" {
			t.Fatalf("%s expected neutral Organization, got %v", label, cert.Subject.Organization)
		}
	}
	assertNoBrandLeak("CA", ca1)
	if !strings.HasPrefix(ca1.Subject.CommonName, "Root CA ") {
		t.Fatalf("expected neutral CA CN 'Root CA <hex6>', got %q", ca1.Subject.CommonName)
	}
	// Idempotent reload from disk
	ca2, _, _, err := mgr.EnsureCA()
	if err != nil || ca1.SerialNumber.Cmp(ca2.SerialNumber) != 0 {
		t.Fatalf("EnsureCA reload mismatch: %v", err)
	}

	tlsCfg, fp, err := mgr.ServerTLSConfig("nezia-fleet-mtls", []string{"10.8.1.1", "198.51.100.10"}, true)
	if err != nil || tlsCfg.MinVersion != tls.VersionTLS13 || tlsCfg.ClientAuth != tls.RequireAndVerifyClientCert || len(fp) != 64 {
		t.Fatalf("ServerTLSConfig: fp=%q err=%v", fp, err)
	}
	srvLeaf, err := x509.ParseCertificate(tlsCfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatalf("parse server leaf: %v", err)
	}
	assertNoBrandLeak("server leaf", srvLeaf)
	if !strings.HasPrefix(srvLeaf.Subject.CommonName, "node-") {
		t.Fatalf("expected neutral server CN 'node-<hex6>', got %q", srvLeaf.Subject.CommonName)
	}

	// Reload with identical SANs MUST reuse persisted leaf cert (same fingerprint across restarts).
	_, fpReload, err := mgr.ServerTLSConfig("nezia-fleet-mtls", []string{"10.8.1.1", "198.51.100.10"}, true)
	if err != nil || fpReload != fp {
		t.Fatalf("expected persisted server cert reuse, got fp1=%q fp2=%q err=%v", fp, fpReload, err)
	}

	// Adding a new SAN MUST re-issue and persist an updated leaf cert.
	_, fpNewSAN, err := mgr.ServerTLSConfig("nezia-fleet-mtls", []string{"10.8.1.1", "198.51.100.10", "198.51.100.11"}, true)
	if err != nil || fpNewSAN == fp {
		t.Fatalf("expected re-issued cert for expanded SANs, got same fp=%q err=%v", fpNewSAN, err)
	}

	cliBundle, err := mgr.IssueClientCert("entry-1")
	if err != nil || len(cliBundle.CertPEM) == 0 || len(cliBundle.KeyPEM) == 0 {
		t.Fatalf("IssueClientCert: %v", err)
	}
	blk, _ := pem.Decode(cliBundle.CertPEM)
	cliLeaf, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatalf("parse client leaf: %v", err)
	}
	assertNoBrandLeak("client leaf", cliLeaf)
	if !strings.HasPrefix(cliLeaf.Subject.CommonName, "agent-") {
		t.Fatalf("expected neutral client CN 'agent-<hex6>', got %q", cliLeaf.Subject.CommonName)
	}
}
