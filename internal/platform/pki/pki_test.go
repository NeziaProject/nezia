// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pki

import (
	"crypto/tls"
	"testing"
)

func TestPKICAIssueAndMTLSConfig(t *testing.T) {
	t.Parallel()

	mgr := &Manager{Dir: t.TempDir()}
	ca1, _, caPEM, err := mgr.EnsureCA()
	if err != nil || !ca1.IsCA || len(caPEM) == 0 {
		t.Fatalf("EnsureCA 1: %v", err)
	}
	// Idempotent reload from disk
	ca2, _, _, err := mgr.EnsureCA()
	if err != nil || ca1.SerialNumber.Cmp(ca2.SerialNumber) != 0 {
		t.Fatalf("EnsureCA reload mismatch: %v", err)
	}

	tlsCfg, fp, err := mgr.ServerTLSConfig("mp", []string{"10.8.1.1", "198.51.100.10"}, true)
	if err != nil || tlsCfg.MinVersion != tls.VersionTLS13 || tlsCfg.ClientAuth != tls.RequireAndVerifyClientCert || len(fp) != 64 {
		t.Fatalf("ServerTLSConfig: fp=%q err=%v", fp, err)
	}

	cliBundle, err := mgr.IssueClientCert("entry-1")
	if err != nil || len(cliBundle.CertPEM) == 0 || len(cliBundle.KeyPEM) == 0 {
		t.Fatalf("IssueClientCert: %v", err)
	}
}
