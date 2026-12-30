// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const testED25519Key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test@nezia"

func TestApplySSHHardeningFailClosedWithoutKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	authKeys := filepath.Join(dir, "authorized_keys")
	dropIn := filepath.Join(dir, "99-nezia-hardening.conf")

	_, err := ApplySSHHardening(context.Background(), &agentv1.SSHHardenSpec{
		RequestID:           "req-1",
		DisablePasswordAuth: true,
	}, &SSHHardenHooks{
		AuthorizedKeysPath: authKeys,
		DropInPath:         dropIn,
		Fail2banJailPath:   filepath.Join(dir, "f2b.conf"),
		ValidateSSHD:       func(context.Context) error { return nil },
		ReloadSSHD:         func(context.Context) error { return nil },
		SyncFirewallPort:   func(context.Context, int) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "no authorized SSH keys") {
		t.Fatalf("expected fail-closed error when no keys exist, got: %v", err)
	}
	if _, statErr := os.Stat(dropIn); !os.IsNotExist(statErr) {
		t.Fatalf("expected drop-in not to be written on fail-closed refusal")
	}
}

func TestApplySSHHardeningInstallsKeyAndWritesDropIn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	authKeys := filepath.Join(dir, "ssh", "authorized_keys")
	dropIn := filepath.Join(dir, "sshd_config.d", "99-nezia-hardening.conf")
	validated := false
	reloaded := false
	fwPort := 0

	var order []string
	detail, err := ApplySSHHardening(context.Background(), &agentv1.SSHHardenSpec{
		RequestID:           "req-2",
		DisablePasswordAuth: true,
		SSHPort:             5559,
		AuthorizedKey:       testED25519Key,
	}, &SSHHardenHooks{
		AuthorizedKeysPath: authKeys,
		DropInPath:         dropIn,
		Fail2banJailPath:   filepath.Join(dir, "f2b", "99-nezia-ssh.conf"),
		ValidateSSHD:       func(context.Context) error { validated = true; order = append(order, "validate"); return nil },
		ReloadSSHD:         func(context.Context) error { reloaded = true; order = append(order, "reload"); return nil },
		SyncFirewallPort:   func(_ context.Context, port int) error { fwPort = port; order = append(order, "fw"); return nil },
	})
	if err != nil {
		t.Fatalf("ApplySSHHardening failed: %v", err)
	}
	if !validated || !reloaded || fwPort != 5559 {
		t.Fatalf("expected validate=true reload=true fwPort=5559, got %v/%v/%d", validated, reloaded, fwPort)
	}
	if strings.Join(order, "->") != "fw->validate->reload" {
		t.Fatalf("expected firewall sync BEFORE sshd reload, got %v", order)
	}
	if !strings.Contains(detail, "key:added") || !strings.Contains(detail, "password_auth:off") || !strings.Contains(detail, "port:5559") {
		t.Fatalf("unexpected detail: %q", detail)
	}
	if got := CountAuthorizedKeys(authKeys); got != 1 {
		t.Fatalf("CountAuthorizedKeys = %d, want 1", got)
	}
	raw, err := os.ReadFile(dropIn)
	if err != nil {
		t.Fatalf("read drop-in: %v", err)
	}
	content := string(raw)
	for _, want := range []string{"PasswordAuthentication no", "PermitRootLogin prohibit-password", "Port 5559"} {
		if !strings.Contains(content, want) {
			t.Fatalf("drop-in missing %q:\n%s", want, content)
		}
	}
}

func TestApplySSHHardeningRollsBackOnInvalidSSHD(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	authKeys := filepath.Join(dir, "authorized_keys")
	dropIn := filepath.Join(dir, "99-nezia-hardening.conf")
	if err := os.WriteFile(authKeys, []byte(testED25519Key+"\n"), 0o600); err != nil {
		t.Fatalf("write authorized_keys: %v", err)
	}
	orig := []byte("# previous config\n")
	if err := os.WriteFile(dropIn, orig, 0o644); err != nil {
		t.Fatalf("write orig drop-in: %v", err)
	}

	_, err := ApplySSHHardening(context.Background(), &agentv1.SSHHardenSpec{
		RequestID:           "req-3",
		DisablePasswordAuth: true,
	}, &SSHHardenHooks{
		AuthorizedKeysPath: authKeys,
		DropInPath:         dropIn,
		Fail2banJailPath:   filepath.Join(dir, "f2b.conf"),
		ValidateSSHD:       func(context.Context) error { return errors.New("syntax error") },
		ReloadSSHD:         func(context.Context) error { t.Fatal("reload must not run on invalid sshd -t"); return nil },
		SyncFirewallPort:   func(context.Context, int) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got: %v", err)
	}
	after, _ := os.ReadFile(dropIn)
	if !bytes.Equal(after, orig) {
		t.Fatalf("drop-in not restored: got %q, want %q", string(after), string(orig))
	}
}

func TestSSHHardeningAbortsOnFirewallFailureAndD47Rendering(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	authKeys := filepath.Join(dir, "authorized_keys")
	dropIn := filepath.Join(dir, "00-nezia-hardening.conf")
	_ = os.WriteFile(authKeys, []byte(testED25519Key+"\n"), 0o600)

	_, err := ApplySSHHardening(context.Background(), &agentv1.SSHHardenSpec{
		RequestID: "req-4",
		SSHPort:   5559,
	}, &SSHHardenHooks{
		AuthorizedKeysPath: authKeys,
		DropInPath:         dropIn,
		Fail2banJailPath:   filepath.Join(dir, "f2b.conf"),
		ValidateSSHD:       func(context.Context) error { t.Fatal("must not write/validate sshd when firewall fails"); return nil },
		ReloadSSHD:         func(context.Context) error { t.Fatal("must not reload sshd when firewall fails"); return nil },
		SyncFirewallPort:   func(context.Context, int) error { return errors.New("nft blocked") },
	})
	if err == nil || !strings.Contains(err.Error(), "nft blocked") {
		t.Fatalf("expected fail-closed firewall error, got %v", err)
	}

	ruleset := `table inet filter {
	chain input {
		type filter hook input priority 0; policy drop;
		tcp dport 22 accept
	}
}
table ip6 filter {
	chain input {
		type filter hook input priority 0; policy drop;
	}
}`
	if got := FindDropInputChainsWithoutPort(ruleset, 22); len(got) != 0 {
		t.Fatalf("port 22 already allowed, got %+v", got)
	}
	if got := FindDropInputChainsWithoutPort(ruleset, 5559); len(got) != 1 || got[0].table != "filter" {
		t.Fatalf("expected 1 inet drop chain missing 5559, got %+v", got)
	}

	d47 := RenderD47NFT()
	if !strings.Contains(d47, "hook input priority -150") || !strings.Contains(d47, "hook forward priority -150") {
		t.Fatalf("D-47 nft must guard both input and forward:\n%s", d47)
	}
	if _, rErr := RenderDefaultDenyInputNFT(&InputFirewallConfig{}); rErr == nil {
		t.Fatal("default-deny input MUST refuse empty SSHPorts")
	}
	inDoc, err := RenderDefaultDenyInputNFT(&InputFirewallConfig{
		SSHPorts: []int{5559}, UDPPorts: []int{443, 41234}, AllowHTTP: true, HasMTLS: true,
	})
	if err != nil {
		t.Fatalf("RenderDefaultDenyInputNFT: %v", err)
	}
	for _, want := range []string{"policy drop;", "tcp dport { 5559 } accept", "udp dport { 443, 41234 } accept", "tcp dport { 80, 443 } accept", "meta mark 0x4e5a4d54 accept"} {
		if !strings.Contains(inDoc, want) {
			t.Fatalf("missing %q in nezia_input:\n%s", want, inDoc)
		}
	}
}

func TestRenderMergedSSHDDropInCaseInsensitiveDedup(t *testing.T) {
	t.Parallel()
	prev := strings.Join([]string{
		"# custom",
		"port 5559",
		"Port 2222",
		"passwordauthentication no",
		"MaxAuthTries 3",
		"maxauthtries 5",
		"AllowUsers root",
	}, "\n")

	passOff, port := parseExistingDropIn(prev)
	if !passOff || port != 5559 {
		t.Fatalf("parseExistingDropIn = (%v, %d), want (true, 5559)", passOff, port)
	}

	got := renderMergedSSHDDropIn(prev, passOff, 5559)
	if strings.Count(strings.ToLower(got), "\nport ") != 1 {
		t.Fatalf("expected exactly one Port directive, got:\n%s", got)
	}
	if strings.Count(strings.ToLower(got), "passwordauthentication ") != 1 {
		t.Fatalf("expected exactly one PasswordAuthentication directive, got:\n%s", got)
	}
	if !strings.Contains(got, "MaxAuthTries 3\n") || strings.Contains(got, "maxauthtries 5") {
		t.Fatalf("expected case-insensitive dedup of extra directives, got:\n%s", got)
	}
	if !strings.Contains(got, "AllowUsers root\n") {
		t.Fatalf("expected extra directive AllowUsers to be preserved, got:\n%s", got)
	}
}
