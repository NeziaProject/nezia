// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package driver provides the 3-tier dataplane targets (Host Kernel DKMS,
// Host Userspace amneziawg-go, and Docker Nezia Lite / fallback) plus adopt-v1 discovery.
package driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// Target abstracts command and file operations across host (kernel/userspace) and Docker runtimes.
type Target interface {
	Exec(ctx context.Context, args ...string) ([]byte, error)
	ReadFile(ctx context.Context, filePath string) ([]byte, error)
	WriteFile(ctx context.Context, filePath string, data []byte) error
	Restart(ctx context.Context) error
	Status(ctx context.Context) (string, error)
}

// DetectEngine selects the best available VPN execution tier on the current Linux host:
// 1) Host Kernel DKMS (amneziawg.ko) -> 2) Host Userspace (amneziawg-go) -> 3) Docker fallback.
func DetectEngine(ctx context.Context) domain.DataplaneEngine {
	if _, err := os.Stat("/sys/module/amneziawg"); err == nil {
		return domain.EngineKernel
	}
	if err := exec.CommandContext(ctx, "modprobe", "-n", "amneziawg").Run(); err == nil {
		return domain.EngineKernel
	}
	if _, err := os.Stat("/dev/net/tun"); err == nil {
		if _, lookErr := exec.LookPath("amneziawg-go"); lookErr == nil {
			return domain.EngineUserspace
		}
	}
	if _, err := exec.LookPath("docker"); err == nil {
		return domain.EngineDocker
	}
	return domain.EngineUserspace
}

// NewTarget returns a HostTarget when container is "" or "host", otherwise a DockerTarget.
func NewTarget(container, serviceUnit string) Target {
	c := strings.TrimSpace(container)
	if c == "" || c == "host" {
		return &HostTarget{ServiceUnit: serviceUnit}
	}
	return &DockerTarget{Container: c}
}

// HostTarget executes operations directly on the host (Kernel DKMS or Userspace amneziawg-go, 0 Docker).
type HostTarget struct {
	ServiceUnit string
}

// Exec runs a host binary directly with context cancellation.
func (h *HostTarget) Exec(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errors.New("empty host exec args")
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // args are controlled internally by reconcilers
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("host exec %s: %w (%s)", args[0], err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// ReadFile reads a host config file.
func (h *HostTarget) ReadFile(_ context.Context, filePath string) ([]byte, error) {
	return os.ReadFile(filePath)
}

// WriteFile atomically writes a host config file (mode 0600, temp+rename).
func (h *HostTarget) WriteFile(_ context.Context, filePath string, data []byte) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".nezia-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if err = tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err = tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, filePath)
}

// Restart restarts the associated host systemd unit when configured.
func (h *HostTarget) Restart(ctx context.Context) error {
	if h.ServiceUnit == "" {
		return nil
	}
	_, err := h.Exec(ctx, "systemctl", "restart", h.ServiceUnit)
	return err
}

// Status reports "running" when the host interface or systemd service is active.
func (h *HostTarget) Status(ctx context.Context) (string, error) {
	if h.ServiceUnit == "" {
		return "running", nil
	}
	out, err := h.Exec(ctx, "systemctl", "is-active", h.ServiceUnit)
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	if strings.TrimSpace(string(out)) == "active" {
		return "running", nil
	}
	return strings.TrimSpace(string(out)), nil
}

// DockerTarget manages Nezia Lite adopted Amnezia containers or fallback Docker containers.
type DockerTarget struct {
	Container string
}

// Exec runs args inside the target container via `docker exec`.
func (d *DockerTarget) Exec(ctx context.Context, args ...string) ([]byte, error) {
	full := append([]string{"exec", d.Container}, args...)
	cmd := exec.CommandContext(ctx, "docker", full...) //nolint:gosec // container and args controlled by agent
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("docker exec %s: %w (%s)", d.Container, err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// ReadFile reads a file from inside the Docker container.
func (d *DockerTarget) ReadFile(ctx context.Context, filePath string) ([]byte, error) {
	return d.Exec(ctx, "cat", filePath)
}

// WriteFile writes data to filePath inside the Docker container via stdin.
func (d *DockerTarget) WriteFile(ctx context.Context, filePath string, data []byte) error {
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", d.Container, "sh", "-c", "cat > \"$1\"", "--", filePath) //nolint:gosec // filePath comes from server_config
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker write %s:%s: %w (%s)", d.Container, filePath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Restart restarts the Docker container.
func (d *DockerTarget) Restart(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "docker", "restart", d.Container) //nolint:gosec // container validated by reconciler
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker restart %s: %w (%s)", d.Container, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Status inspects the Docker container state.
func (d *DockerTarget) Status(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Status}}", d.Container) //nolint:gosec // container validated by reconciler
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "unknown", fmt.Errorf("docker inspect %s: %w", d.Container, err)
	}
	return strings.TrimSpace(string(out)), nil
}
