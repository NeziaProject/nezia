// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const (
	// RandomAWGPortMin is the lower bound for conflict-free random AWG UDP port selection.
	RandomAWGPortMin = 30000
	// RandomAWGPortMax is the upper bound for conflict-free random AWG UDP port selection.
	RandomAWGPortMax = 60000
	// AWGSetupRebootExitCode signals nezia-agent that a new kernel was installed and a reboot is needed.
	AWGSetupRebootExitCode = 76
)

// RandomAWGPort picks a cryptographically random UDP port in [30000, 60000] avoiding used ports.
func RandomAWGPort(used []int) int {
	span := big.NewInt(int64(RandomAWGPortMax - RandomAWGPortMin + 1))
	for range 64 {
		n, err := rand.Int(rand.Reader, span)
		if err != nil {
			break
		}
		candidate := RandomAWGPortMin + int(n.Int64())
		if !slices.Contains(used, candidate) {
			return candidate
		}
	}
	for p := RandomAWGPortMin; p <= RandomAWGPortMax; p++ {
		if !slices.Contains(used, p) {
			return p
		}
	}
	return RandomAWGPortMin
}

var (
	reLoneRandomBlob = regexp.MustCompile(`^<r\s+\d+>$`)
	reSafeIfaceName  = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,15}$`)
	reSafeSubnetPfx  = regexp.MustCompile(`^10\.\d{1,3}\.\d{1,3}$`)
)

// AWG31PlanOptions configures BuildAWG31Plan for either kernel DKMS or userspace amneziawg-go.
type AWG31PlanOptions struct {
	Mode                   string // parallel | inplace
	Engine                 string // kernel (default) | userspace
	InterfaceName          string
	ListenPort             int
	SubnetPrefix           string
	I1                     string
	UpgradeKernelAndReboot bool
}

// AWG31UpgradePlan contains fresh cryptographically valid AWG 3.1+ Mode A parameters
// and an operator script (parallel zero-downtime or in-place cutover).
type AWG31UpgradePlan struct {
	Mode                   string            `json:"mode"`   // parallel | inplace
	Engine                 string            `json:"engine"` // kernel | userspace
	UpgradeKernelAndReboot bool              `json:"upgrade_kernel_and_reboot,omitempty"`
	InterfaceName          string            `json:"interface_name"`
	ListenPort             int               `json:"listen_port"`
	SubnetPrefix           string            `json:"subnet_prefix"`
	HeaderProtectionKey    string            `json:"header_protection_key"`
	I1                     string            `json:"i1,omitempty"`
	Params                 map[string]string `json:"params"`
	Script                 string            `json:"script"`
	I1GeneratorURL         string            `json:"i1_generator_url,omitempty"`
	I1Warning              string            `json:"i1_warning,omitempty"`
}

// ValidateI1Signature validates an optional CPS I1 signature packet string.
func ValidateI1Signature(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if _, err := SanitizeWGValue("I1", s); err != nil {
		return "", err
	}
	if reLoneRandomBlob.MatchString(s) {
		return "", fmt.Errorf("%w: lone <r N> random blob is detected by DPI — use a real QUIC/DNS capture (<b 0x...>)", domain.ErrInvalidInput)
	}
	if !strings.Contains(s, "<b 0x") && !strings.Contains(s, "<t>") && !strings.Contains(s, "<c>") {
		return "", fmt.Errorf("%w: I1 must contain valid AmneziaWG CPS tags (e.g. <b 0x...><r 32>)", domain.ErrInvalidInput)
	}
	return s, nil
}

// BuildAWG31UpgradePlan generates a kernel DKMS AWG 3.1+ Mode A config script.
func BuildAWG31UpgradePlan(mode, targetIface string, listenPort int, subnetPrefix, rawI1 string) (*AWG31UpgradePlan, error) {
	return BuildAWG31Plan(&AWG31PlanOptions{
		Mode:          mode,
		Engine:        "kernel",
		InterfaceName: targetIface,
		ListenPort:    listenPort,
		SubnetPrefix:  subnetPrefix,
		I1:            rawI1,
	})
}

// BuildAWG31Plan generates a ready-to-run AWG 3.1+ Mode A setup script for kernel or userspace engines.
// Server private keys are generated strictly on the VDS itself (never stored in SQLite).
func BuildAWG31Plan(opts *AWG31PlanOptions) (*AWG31UpgradePlan, error) {
	if opts == nil {
		opts = &AWG31PlanOptions{}
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "parallel"
	}
	if mode != "parallel" && mode != "inplace" {
		return nil, fmt.Errorf("%w: mode must be 'parallel' or 'inplace'", domain.ErrInvalidInput)
	}
	engine := strings.ToLower(strings.TrimSpace(opts.Engine))
	if engine == "" || engine == "auto" {
		engine = "kernel"
	}
	if engine != "kernel" && engine != "userspace" {
		return nil, fmt.Errorf("%w: engine must be 'kernel' or 'userspace'", domain.ErrInvalidInput)
	}
	iface := strings.TrimSpace(opts.InterfaceName)
	if iface == "" {
		iface = "awg-31"
		if mode == "inplace" {
			iface = "awg0"
		}
	}
	if !reSafeIfaceName.MatchString(iface) {
		return nil, fmt.Errorf("%w: invalid interface name %q", domain.ErrInvalidInput, iface)
	}
	listenPort := opts.ListenPort
	if listenPort == 0 {
		listenPort = RandomAWGPort(nil)
	}
	if listenPort < 1024 || listenPort > 65535 {
		return nil, fmt.Errorf("%w: listen_port must be between 1024 and 65535", domain.ErrInvalidInput)
	}
	subnet := strings.TrimSpace(opts.SubnetPrefix)
	if subnet == "" {
		subnet = "10.9.31"
	}
	if !reSafeSubnetPfx.MatchString(subnet) {
		return nil, fmt.Errorf("%w: subnet_prefix must look like 10.x.y", domain.ErrInvalidInput)
	}
	i1, err := ValidateI1Signature(opts.I1)
	if err != nil {
		return nil, err
	}
	hpk, err := GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}

	params := defaultAWG31Params(hpk, i1)
	var i1Warn string
	if i1 == "" {
		i1Warn = "I1 is empty: recommended to generate an RFC-valid QUIC Initial CPS packet using the built-in generator before running in strict DPI regions."
	}

	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
	b.WriteString(fmt.Sprintf("# Nezia 2.0 — Self-Contained AmneziaWG 3.1+ Mode A Setup (%s, engine=%s)\n", mode, engine))
	if engine == "userspace" {
		writeUserspaceInstallScript(&b)
	} else {
		writeKernelInstallScript(&b, opts.UpgradeKernelAndReboot)
	}
	writeAWGConfAndStart(&b, mode, engine, iface, subnet, listenPort, hpk, i1)

	return &AWG31UpgradePlan{
		Mode:                   mode,
		Engine:                 engine,
		UpgradeKernelAndReboot: engine == "kernel" && opts.UpgradeKernelAndReboot,
		InterfaceName:          iface,
		ListenPort:             listenPort,
		SubnetPrefix:           subnet,
		HeaderProtectionKey:    hpk,
		I1:                     i1,
		Params:                 params,
		Script:                 b.String(),
		I1Warning:              i1Warn,
	}, nil
}

func defaultAWG31Params(hpk, i1 string) map[string]string {
	params := map[string]string{
		"Jc": "6", "Jmin": "10", "Jmax": "50",
		"S1": "12", "S2": "12", "S3": "12", "S4": "12",
		"H1": "1", "H2": "2", "H3": "3", "H4": "4",
		"HeaderProtectionKey":  hpk,
		"RekeyAfterTime":       "100-120",
		"RekeyTimeout":         "3-7",
		"RejectAfterTime":      "150-180",
		"KeepaliveTimeout":     "5-15",
		"MaxHandshakeAttempts": "15-20",
		"RandomTrailers":       "on",
		"DisableCookies":       "on",
	}
	if i1 != "" {
		params["I1"] = i1
	}
	return params
}
