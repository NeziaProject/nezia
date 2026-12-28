// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// CommandRunner abstracts ip / awg-quick / awg execution for hermetic unit tests.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type osCommandRunner struct{}

func (osCommandRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // controlled fixed network binaries and validated uplink names
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// Manager reconciles backbone AWG interfaces (Table = off) and Linux policy routing (table 100 + kill-switch).
type Manager struct {
	ConfDir  string
	Runner   CommandRunner
	NFTApply func(ctx context.Context, script string) error
	Log      *slog.Logger

	probeMu    sync.RWMutex
	probeMarks map[string]uint32
	probeSlots int
}

// ProbeMark returns the SO_MARK assigned to iface for Table = off probing (0 if unset).
func (m *Manager) ProbeMark(iface string) uint32 {
	m.probeMu.RLock()
	defer m.probeMu.RUnlock()
	return m.probeMarks[iface]
}

// NewManager creates a Manager backed by host ip/awg-quick tools.
func NewManager(log *slog.Logger) *Manager {
	return &Manager{
		ConfDir: defaultAWGConfDir,
		Runner:  osCommandRunner{},
		Log:     log,
	}
}

// EnsureInterfaces provisions on-host configs/keys and brings up enabled uplinks.
// Returns uplink -> derived public key and uplink -> last config/bring-up error (P0-4).
func (m *Manager) EnsureInterfaces(ctx context.Context, pol *agentv1.UplinksPolicy) (pubKeys, configErrs map[string]string, err error) {
	pubKeys = make(map[string]string, len(pol.Uplinks))
	configErrs = make(map[string]string)
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		pub, changed, cfgErr := EnsureOnHostConfig(m.ConfDir, u)
		if pub != "" {
			pubKeys[u.Name] = pub
		}
		if cfgErr != nil {
			configErrs[u.Name] = cfgErr.Error()
			if m.Log != nil {
				m.Log.Warn("uplink config sync failed", "uplink", u.Name, "error", cfgErr)
			}
			continue
		}
		if !u.Managed {
			continue
		}
		if !u.Enabled {
			_, _ = m.Runner.Run(ctx, "awg-quick", "down", u.Name)
			_, _ = m.Runner.Run(ctx, "systemctl", "disable", "awg-quick@"+u.Name)
			continue
		}
		if !m.interfaceExists(ctx, u.Name) {
			if out, upErr := m.Runner.Run(ctx, "awg-quick", "up", u.Name); upErr != nil {
				configErrs[u.Name] = fmt.Sprintf("awg-quick up: %v (%s)", upErr, out)
				if m.Log != nil {
					m.Log.Warn("awg-quick up failed", "uplink", u.Name, "error", upErr, "output", out)
				}
				continue
			}
		} else if changed {
			// Restart interface cleanly so updated AWG 3.1+ obfuscation/endpoint takes effect.
			_, _ = m.Runner.Run(ctx, "awg-quick", "down", u.Name)
			if out, upErr := m.Runner.Run(ctx, "awg-quick", "up", u.Name); upErr != nil {
				configErrs[u.Name] = fmt.Sprintf("awg-quick reload: %v (%s)", upErr, out)
				if m.Log != nil {
					m.Log.Warn("awg-quick reload failed", "uplink", u.Name, "error", upErr, "output", out)
				}
				continue
			}
		}
		// Ensure managed uplink survives cold reboot via systemd even before agent connects (N-3).
		_, _ = m.Runner.Run(ctx, "systemctl", "enable", "awg-quick@"+u.Name)
	}
	return pubKeys, configErrs, nil
}

// EnsurePolicyRouting configures `ip rule fwmark <mark> lookup <table>` and the fail-closed
// `blackhole default metric 100` kill-switch inside routing table 100.
func (m *Manager) EnsurePolicyRouting(ctx context.Context, pol *agentv1.UplinksPolicy) error {
	table := pol.RoutingTable
	if table <= 0 {
		table = 100
	}
	mark := strings.TrimSpace(pol.FWMark)
	if mark == "" {
		mark = "0x10"
	}
	tableStr := strconv.Itoa(table)

	if !pol.Enabled {
		_, _ = m.Runner.Run(ctx, "ip", "rule", "del", "fwmark", mark+"/"+mark, "lookup", tableStr, "pref", "100")
		_, _ = m.Runner.Run(ctx, "ip", "route", "flush", "table", tableStr)
		m.clearProbeRouting(ctx)
		_ = m.SyncUplinkNFT(ctx, pol)
		return nil
	}

	rulesOut, _ := m.Runner.Run(ctx, "ip", "rule", "show")
	if !hasIPRule(rulesOut, "100", mark, tableStr) {
		if out, err := m.Runner.Run(ctx, "ip", "rule", "add", "fwmark", mark+"/"+mark, "lookup", tableStr, "pref", "100"); err != nil {
			return fmt.Errorf("add ip rule fwmark %s -> table %s: %w (%s)", mark, tableStr, err, out)
		}
	}
	if pol.KillSwitch {
		if out, err := m.Runner.Run(ctx, "ip", "route", "replace", "blackhole", "default", "table", tableStr, "metric", "100"); err != nil {
			return fmt.Errorf("set blackhole kill-switch table %s: %w (%s)", tableStr, err, out)
		}
	} else {
		_, _ = m.Runner.Run(ctx, "ip", "route", "del", "blackhole", "default", "table", tableStr, "metric", "100")
	}
	m.syncProbeRouting(ctx, pol, rulesOut)
	if err := m.SyncUplinkNFT(ctx, pol); err != nil && m.Log != nil {
		m.Log.Warn("uplink nftables sync failed", "error", err)
	}
	return nil
}

func (m *Manager) syncProbeRouting(ctx context.Context, pol *agentv1.UplinksPolicy, rulesOut string) {
	marks := make(map[string]uint32, len(pol.Uplinks))
	prefStr := strconv.Itoa(probeRulePref)
	slot := 0
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		if !u.Enabled || !reUplinkIface.MatchString(strings.TrimSpace(u.Name)) {
			continue
		}
		pm := probeMarkForIndex(slot)
		pt := strconv.Itoa(probeTableForIndex(slot))
		pmHex := fmt.Sprintf("0x%x", pm)
		if !hasIPRule(rulesOut, prefStr, pmHex, pt) {
			_, _ = m.Runner.Run(ctx, "ip", "rule", "add", "fwmark", pmHex, "lookup", pt, "pref", prefStr)
		}
		_, _ = m.Runner.Run(ctx, "ip", "route", "replace", "default", "dev", u.Name, "table", pt)
		marks[u.Name] = pm
		slot++
	}
	m.probeMu.Lock()
	prevSlots := m.probeSlots
	m.probeMarks = marks
	m.probeSlots = slot
	m.probeMu.Unlock()
	for i := slot; i < prevSlots; i++ {
		pmHex := fmt.Sprintf("0x%x", probeMarkForIndex(i))
		pt := strconv.Itoa(probeTableForIndex(i))
		_, _ = m.Runner.Run(ctx, "ip", "rule", "del", "fwmark", pmHex, "lookup", pt, "pref", prefStr)
		_, _ = m.Runner.Run(ctx, "ip", "route", "flush", "table", pt)
	}
}

func (m *Manager) clearProbeRouting(ctx context.Context) {
	m.probeMu.Lock()
	prevSlots := m.probeSlots
	m.probeMarks = nil
	m.probeSlots = 0
	m.probeMu.Unlock()
	prefStr := strconv.Itoa(probeRulePref)
	for i := range prevSlots {
		pmHex := fmt.Sprintf("0x%x", probeMarkForIndex(i))
		pt := strconv.Itoa(probeTableForIndex(i))
		_, _ = m.Runner.Run(ctx, "ip", "rule", "del", "fwmark", pmHex, "lookup", pt, "pref", prefStr)
		_, _ = m.Runner.Run(ctx, "ip", "route", "flush", "table", pt)
	}
}

// hasIPRule checks whether any single line of `ip rule show` matches pref, fwmark, and lookup table.
func hasIPRule(rulesOut, pref, mark, table string) bool {
	prefTok := pref + ":"
	markTok := strings.ToLower(strings.TrimSpace(mark))
	lookupTok := "lookup " + table
	for line := range strings.SplitSeq(rulesOut, "\n") {
		low := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(low, prefTok) && strings.Contains(low, "fwmark "+markTok) && strings.Contains(low, lookupTok) {
			return true
		}
	}
	return false
}

// SwitchActive switches the active default route in routing table 100 to activeIface (metric 10).
// When activeIface is empty, the metric-10 default route is removed so traffic falls into blackhole metric 100.
func (m *Manager) SwitchActive(ctx context.Context, table int, activeIface string) error {
	if table <= 0 {
		table = 100
	}
	tableStr := strconv.Itoa(table)
	if strings.TrimSpace(activeIface) == "" {
		_, _ = m.Runner.Run(ctx, "ip", "route", "del", "default", "table", tableStr, "metric", "10")
		return nil
	}
	if out, err := m.Runner.Run(ctx, "ip", "route", "replace", "default", "dev", activeIface, "table", tableStr, "metric", "10"); err != nil {
		return fmt.Errorf("switch table %s active dev %s: %w (%s)", tableStr, activeIface, err, out)
	}
	return nil
}

func (m *Manager) interfaceExists(ctx context.Context, iface string) bool {
	_, err := m.Runner.Run(ctx, "ip", "link", "show", "dev", iface)
	return err == nil
}
