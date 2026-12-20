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
		"HeaderProtectionKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"RandomTrailers":      "on",
		"DisableCookies":      "on",
		"RekeyAfterTime":      "90-150",
		"Jc":                  "6",
		"Jmin":                "40",
		"Jmax":                "200",
		"S1":                  "41", "S2": "41", "S3": "41", "S4": "41",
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
