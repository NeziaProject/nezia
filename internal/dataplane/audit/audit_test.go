// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

func TestLintAWG31ModeAAndLegacy(t *testing.T) {
	t.Parallel()

	modeA := map[string]string{
		"HeaderProtectionKey":    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"ContentPaddingAddition": "0-48",
		"RandomTrailers":         "on",
		"DisableCookies":         "on",
		"RekeyAfterTime":         "90-150",
		"Jc":                     "6",
		"Jmin":                   "40",
		"Jmax":                   "200",
		"S1":                     "41", "S2": "41", "S3": "41", "S4": "41",
		"H1": "1", "H2": "2", "H3": "3", "H4": "4",
		"I1": "<b 0x" + strings.Repeat("ab", 120) + ">",
	}
	if got := DetectAWGMode(modeA); got != "3.1-mode-a" {
		t.Fatalf("DetectAWGMode: got %q want 3.1-mode-a", got)
	}
	errs, warns := LintAWGInterface(modeA)
	if len(errs) != 0 || len(warns) != 0 {
		t.Fatalf("valid AWG 3.1 Mode A should have 0 issues, got errs=%v warns=%v", errs, warns)
	}

	// Short QUIC v1 Initial (< 1200 B) and legacy static defaults (S1=12, Jmax=50, no ContentPaddingAddition).
	shortStatic := map[string]string{
		"HeaderProtectionKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"RandomTrailers":      "on",
		"DisableCookies":      "on",
		"RekeyAfterTime":      "100-120",
		"Jc":                  "6", "Jmin": "10", "Jmax": "50",
		"S1": "12", "S2": "12", "S3": "12", "S4": "12",
		"H1": "1", "H2": "2", "H3": "3", "H4": "4",
		"I1": "<b 0xc300000001" + strings.Repeat("aa", 195) + ">",
	}
	_, sWarns := LintAWGInterface(shortStatic)
	joined := strings.Join(sWarns, " | ")
	for _, want := range []string{"ContentPaddingAddition", "legacy static AWG 3.1 defaults", "< 1200 B"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected warning containing %q, got %v", want, sWarns)
		}
	}

	legacy := map[string]string{
		"Jc": "4", "Jmin": "40", "Jmax": "120",
		"S1": "15", "S2": "71", "S3": "10", "S4": "10",
		"H1": "100", "H2": "200", "H3": "300", "H4": "400",
	}
	if got := DetectAWGMode(legacy); got != "2.0" {
		t.Fatalf("DetectAWGMode legacy: got %q want 2.0", got)
	}
	errs, warns = LintAWGInterface(legacy)
	if len(errs) == 0 || len(warns) == 0 {
		t.Fatalf("expected S1+56==S2 error and Mode A warning, got errs=%v warns=%v", errs, warns)
	}
}

func TestParseMemInfoAndScore(t *testing.T) {
	t.Parallel()

	var sa agentv1.SystemAudit
	ParseMemInfo("MemTotal: 1048576 kB\nMemAvailable: 524288 kB\nSwapTotal: 524288 kB\n", &sa)
	if sa.RAMTotalMB != 1024 || sa.RAMUsedMB != 512 || sa.SwapTotalMB != 512 {
		t.Fatalf("ParseMemInfo mismatch: %+v", sa)
	}
	rep := &agentv1.AuditReport{System: sa}
	if s := ComputeScore(rep); s != "optimal" {
		t.Fatalf("expected optimal, got %q", s)
	}
	rep.Instances = []agentv1.VPNInstanceAudit{{Name: "awg0", Errors: []string{"bad"}}}
	if s := ComputeScore(rep); s != "critical" {
		t.Fatalf("expected critical, got %q", s)
	}
}

func TestParseSSHEffectiveConfig(t *testing.T) {
	t.Parallel()

	var sa agentv1.SystemAudit
	ParseSSHEffectiveConfig("port 5559\npasswordauthentication no\nkbdinteractiveauthentication no\n", &sa)
	if sa.SSHPort != 5559 || !sa.SSHPasswordAuthOff {
		t.Fatalf("expected port 5559 and key-only true, got %+v", sa)
	}

	var sa22 agentv1.SystemAudit
	ParseSSHEffectiveConfig("port 22\npasswordauthentication no\n", &sa22)
	if sa22.SSHPort != 22 || !sa22.SSHPasswordAuthOff {
		t.Fatalf("standard port 22 with PasswordAuthentication no should pass, got %+v", sa22)
	}

	var saWeak agentv1.SystemAudit
	ParseSSHEffectiveConfig("port 22\npasswordauthentication yes\n", &saWeak)
	if saWeak.SSHPasswordAuthOff {
		t.Fatalf("password auth yes must not pass key-only check: %+v", saWeak)
	}
}

func TestEvaluateHostNetworkSecurityCritical8443AndMeshConflict(t *testing.T) {
	t.Parallel()

	// 00000000:20FB == 0.0.0.0:8443 in LISTEN (0A) state.
	procOpen := "  0: 00000000:20FB 00000000:0000 0A 00000000:00000000\n"
	procLoop := "  0: 0100007F:20FB 00000000:0000 0A 00000000:00000000\n"

	var saCrit agentv1.SystemAudit
	EvaluateHostNetworkSecurity(procOpen, "", "table inet filter { chain input { policy accept; } }", &saCrit)
	if len(saCrit.CriticalIssues) == 0 {
		t.Fatal("expected CRITICAL issue for unprotected non-loopback :8443")
	}
	if s := ComputeScore(&agentv1.AuditReport{System: saCrit}); s != "critical" {
		t.Fatalf("expected critical score, got %q", s)
	}

	var saLoop agentv1.SystemAudit
	EvaluateHostNetworkSecurity(procLoop, "", "", &saLoop)
	if len(saLoop.CriticalIssues) != 0 {
		t.Fatalf("loopback :8443 must not trigger critical alert, got %v", saLoop.CriticalIssues)
	}

	protectedNFT := `table inet nezia_mtls {
	chain input {
		type filter hook input priority -100; policy accept;
		ip saddr { 198.51.100.10 } tcp dport 8443 meta mark set 0x4e5a4d54 accept
		tcp dport 8443 drop
	}
}`
	var saOK agentv1.SystemAudit
	EvaluateHostNetworkSecurity(procOpen, "", protectedNFT, &saOK)
	if len(saOK.CriticalIssues) != 0 {
		t.Fatalf("allowlisted :8443 should pass, got %v", saOK.CriticalIssues)
	}

	meshConflictNFT := `table inet nezia_mesh {
	chain forward { type filter hook forward priority -5; policy accept; }
}
table inet filter {
	chain forward { type filter hook forward priority 0; policy drop; }
}`
	var saMesh agentv1.SystemAudit
	EvaluateHostNetworkSecurity("", "", meshConflictNFT, &saMesh)
	if len(saMesh.Issues) == 0 || !strings.Contains(saMesh.Issues[0], "meta mark 0x4e5a accept") {
		t.Fatalf("expected mesh/filter drop conflict warning, got %v", saMesh.Issues)
	}

	// P1-2: Smart Entry doctor conflict inspection (external input policy drop & dnat :53).
	seRuleset := `table inet filter {
	chain input {
		type filter hook input priority 0; policy drop;
		tcp dport 22 accept
	}
}
table ip nat {
	chain prerouting {
		type nat hook prerouting priority dstnat; policy accept;
		udp dport 53 dnat to 127.0.0.1:5354
	}
}`
	inDrop, natConf := InspectSmartEntryConflicts(seRuleset, 5353)
	if len(inDrop) != 1 || len(natConf) != 1 {
		t.Fatalf("InspectSmartEntryConflicts = (in=%v, nat=%v), want 1 each", inDrop, natConf)
	}
}

func TestCollectPeerRoutedCIDRsAndMatch(t *testing.T) {
	t.Parallel()
	peers := []agentv1.AdoptedPeer{
		{PublicKey: "p1", AllowedIPs: "10.8.1.3/32, 198.51.100.0/24, 0.0.0.0/0"},
		{PublicKey: "p2", AllowedIPs: "10.8.1.4/32"},
	}
	cidrs := CollectPeerRoutedCIDRs("10.8.1.1/24", peers)
	if len(cidrs) != 1 || cidrs[0].String() != "198.51.100.0/24" {
		t.Fatalf("CollectPeerRoutedCIDRs = %v, want [198.51.100.0/24]", cidrs)
	}
	if !RouteOutputMatchesIface("198.51.100.1 dev awg0 src 10.8.1.1 uid 0", "awg0") {
		t.Fatal("expected awg0 route match")
	}
	if RouteOutputMatchesIface("198.51.100.1 via 203.0.113.1 dev ens3 src 203.0.113.5", "awg0") {
		t.Fatal("ens3 gateway must not match awg0")
	}
}

func TestIsLegacyAgentUnit(t *testing.T) {
	t.Parallel()

	legacyUnit := "[Service]\nRestart=always\nProtectSystem=full\nNoNewPrivileges=true\n"
	if !IsLegacyAgentUnit(legacyUnit, "") {
		t.Fatal("legacy unit without SuccessExitStatus=75/RestartForceExitStatus=75 must be flagged")
	}
	dropIn := "[Service]\nSuccessExitStatus=75 76\nRestartForceExitStatus=75 76\nProtectSystem=no\n"
	if IsLegacyAgentUnit(legacyUnit, dropIn) {
		t.Fatal("legacy unit with full nezia-ota.conf drop-in must pass")
	}
	partialDropIn := "[Service]\nSuccessExitStatus=75 76\nRestartForceExitStatus=75 76\n"
	if !IsLegacyAgentUnit(legacyUnit, partialDropIn) {
		t.Fatal("legacy unit keeping ProtectSystem=full without ProtectSystem=no override must be flagged")
	}
	modernUnit := "[Service]\nRestart=on-failure\nSuccessExitStatus=75 76\nRestartForceExitStatus=75 76\nProtectSystem=no\n"
	if IsLegacyAgentUnit(modernUnit, "") {
		t.Fatal("modern v1.12.1+ unit must not be flagged as legacy")
	}
}

func TestParseProcStatCPU(t *testing.T) {
	t.Parallel()
	raw := "cpu  100 20 80 700 100 0 0 0 0 0\ncpu0 50 10 40 350 50 0 0 0 0 0\n"
	total, idle, ok := ParseProcStatCPU(raw)
	if !ok || total != 1000 || idle != 800 {
		t.Fatalf("ParseProcStatCPU = (%d, %d, %v), want (1000, 800, true)", total, idle, ok)
	}
	if _, _, badOK := ParseProcStatCPU("intr 12345\n"); badOK {
		t.Fatal("expected ok=false when cpu line is absent")
	}
}
