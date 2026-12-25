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
		SyncFirewallPort:   func(context.Context, int) {},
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

	detail, err := ApplySSHHardening(context.Background(), &agentv1.SSHHardenSpec{
		RequestID:           "req-2",
		DisablePasswordAuth: true,
		SSHPort:             5559,
		AuthorizedKey:       testED25519Key,
	}, &SSHHardenHooks{
		AuthorizedKeysPath: authKeys,
		DropInPath:         dropIn,
		Fail2banJailPath:   filepath.Join(dir, "f2b", "99-nezia-ssh.conf"),
		ValidateSSHD:       func(context.Context) error { validated = true; return nil },
		ReloadSSHD:         func(context.Context) error { reloaded = true; return nil },
		SyncFirewallPort:   func(_ context.Context, port int) { fwPort = port },
	})
	if err != nil {
		t.Fatalf("ApplySSHHardening failed: %v", err)
	}
	if !validated || !reloaded || fwPort != 5559 {
		t.Fatalf("expected validate=true reload=true fwPort=5559, got %v/%v/%d", validated, reloaded, fwPort)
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
		SyncFirewallPort:   func(context.Context, int) {},
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got: %v", err)
	}
	after, _ := os.ReadFile(dropIn)
	if !bytes.Equal(after, orig) {
		t.Fatalf("drop-in not restored: got %q, want %q", string(after), string(orig))
	}
}
