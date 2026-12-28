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
	reSafeI1Chars    = regexp.MustCompile(`^[<a-zA-Z0-9\s>]+$`)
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
	if !reSafeI1Chars.MatchString(s) {
		return "", fmt.Errorf("%w: I1 contains disallowed characters (only AmneziaWG CPS tags like <b 0x...><r 32> are allowed)", domain.ErrInvalidInput)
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
	if listenPort != 443 && (listenPort < 1024 || listenPort > 65535) {
		return nil, fmt.Errorf("%w: listen_port must be 443 or between 1024 and 65535", domain.ErrInvalidInput)
	}
	subnet := strings.TrimSpace(opts.SubnetPrefix)
	if subnet == "" {
		subnet = "10.9.31"
	}
	if !reSafeSubnetPfx.MatchString(subnet) {
		return nil, fmt.Errorf("%w: subnet_prefix must look like 10.x.y", domain.ErrInvalidInput)
	}
	i1, i1Warn, err := resolvePlanI1(opts.I1, listenPort)
	if err != nil {
		return nil, err
	}
	hpk, err := GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}

	params := generateAWG31Params(hpk, i1)

	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
	b.WriteString(fmt.Sprintf("# Nezia 2.0 — Self-Contained AmneziaWG 3.1+ Mode A Setup (%s, engine=%s)\n", mode, engine))
	if engine == "userspace" {
		writeUserspaceInstallScript(&b)
	} else {
		writeKernelInstallScript(&b, opts.UpgradeKernelAndReboot)
	}
	writeAWGConfAndStart(&b, mode, engine, iface, subnet, listenPort, params)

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

func resolvePlanI1(raw string, listenPort int) (i1, warn string, err error) {
	v := strings.TrimSpace(raw)
	low := strings.ToLower(v)
	switch low {
	case "none", "off":
		return "", "I1 is disabled: recommended to use an RFC-valid CPS packet (QUIC on UDP 443 or DTLS/STUN on random UDP ports) in strict DPI regions.", nil
	case "", "auto":
		preset := RecommendCPSPresetForPort(listenPort)
		res, gErr := GenerateCPS(string(preset), "")
		if gErr != nil {
			return "", "", gErr
		}
		return res.I1, res.Warning, nil
	case "quic", "dtls", "dns", "stun":
		res, gErr := GenerateCPS(low, "")
		if gErr != nil {
			return "", "", gErr
		}
		w := res.Warning
		if low == "quic" && listenPort != 443 {
			w = "QUIC CPS on a non-443 UDP port is a DPI anomaly; prefer UDP 443 for QUIC or DTLS/STUN for random high ports."
		}
		return res.I1, w, nil
	default:
		clean, vErr := ValidateI1Signature(v)
		return clean, "", vErr
	}
}
