// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const (
	// AmneziaCPSDocsURL points to the official AmneziaWG Custom Protocol Signature (I1-I5) specification.
	AmneziaCPSDocsURL = "https://github.com/amnezia-vpn/amneziawg-tools#custom-protocol-signature-cps"
)

var (
	reLoneRandomBlob = regexp.MustCompile(`^<r\s+\d+>$`)
	reSafeIfaceName  = regexp.MustCompile(`^[a-zA-Z0-9_-]{2,15}$`)
	reSafeSubnetPfx  = regexp.MustCompile(`^10\.\d{1,3}\.\d{1,3}$`)
)

// AWG31UpgradePlan contains fresh cryptographically valid AWG 3.1+ Mode A parameters
// and an operator script (parallel zero-downtime or in-place cutover).
type AWG31UpgradePlan struct {
	Mode                string            `json:"mode"` // parallel | inplace
	InterfaceName       string            `json:"interface_name"`
	ListenPort          int               `json:"listen_port"`
	SubnetPrefix        string            `json:"subnet_prefix"`
	HeaderProtectionKey string            `json:"header_protection_key"`
	I1                  string            `json:"i1,omitempty"`
	Params              map[string]string `json:"params"`
	Script              string            `json:"script"`
	I1GeneratorURL      string            `json:"i1_generator_url"`
	I1Warning           string            `json:"i1_warning,omitempty"`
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

// BuildAWG31UpgradePlan generates a ready-to-run AWG 3.1+ Mode A config script.
// Server private keys are generated strictly on the VDS itself (never stored in SQLite).
func BuildAWG31UpgradePlan(mode, targetIface string, listenPort int, subnetPrefix, rawI1 string) (*AWG31UpgradePlan, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "parallel"
	}
	if mode != "parallel" && mode != "inplace" {
		return nil, fmt.Errorf("%w: mode must be 'parallel' or 'inplace'", domain.ErrInvalidInput)
	}
	iface := strings.TrimSpace(targetIface)
	if iface == "" {
		iface = "awg-31"
		if mode == "inplace" {
			iface = "awg0"
		}
	}
	if !reSafeIfaceName.MatchString(iface) {
		return nil, fmt.Errorf("%w: invalid interface name %q", domain.ErrInvalidInput, iface)
	}
	if listenPort == 0 {
		listenPort = 44820
	}
	if listenPort < 1024 || listenPort > 65535 {
		return nil, fmt.Errorf("%w: listen_port must be between 1024 and 65535", domain.ErrInvalidInput)
	}
	subnet := strings.TrimSpace(subnetPrefix)
	if subnet == "" {
		subnet = "10.9.31"
	}
	if !reSafeSubnetPfx.MatchString(subnet) {
		return nil, fmt.Errorf("%w: subnet_prefix must look like 10.x.y", domain.ErrInvalidInput)
	}
	i1, err := ValidateI1Signature(rawI1)
	if err != nil {
		return nil, err
	}
	hpk, err := GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}

	params := map[string]string{
		"Jc":                   "6",
		"Jmin":                 "10",
		"Jmax":                 "50",
		"S1":                   "12",
		"S2":                   "12",
		"S3":                   "12",
		"S4":                   "12",
		"H1":                   "1",
		"H2":                   "2",
		"H3":                   "3",
		"H4":                   "4",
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

	var i1Line string
	var i1Warn string
	if i1 != "" {
		i1Line = fmt.Sprintf("I1 = %s\n", i1)
	} else {
		i1Warn = "I1 is empty: recommended to paste a real QUIC Initial CPS packet from AmneziaWG CPS generator before running in strict DPI regions."
	}

	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
	b.WriteString("# Nezia 2.0 — Self-Contained AmneziaWG 3.1+ Mode A Upgrade Script (" + mode + ")\n")
	b.WriteString("if ! command -v awg >/dev/null 2>&1 || ! modprobe amneziawg 2>/dev/null; then\n")
	b.WriteString("  if [ \"$(awk '/MemTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 2048)\" -le 1536 ] && [ \"$(awk '/SwapTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 1)\" -eq 0 ] && [ ! -f /swapfile ]; then\n")
	b.WriteString("    echo '==> Adding 1G swapfile for low-RAM DKMS build...'\n")
	b.WriteString("    (fallocate -l 1G /swapfile || dd if=/dev/zero of=/swapfile bs=1M count=1024 status=none) && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile || true\n")
	b.WriteString("  fi\n")
	b.WriteString("  echo '==> Installing native amneziawg-tools and amneziawg DKMS module...'\n")
	b.WriteString("  export DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("  apt-get update -qq\n")
	b.WriteString("  if ! apt-cache show \"linux-headers-$(uname -r)\" >/dev/null 2>&1; then\n")
	b.WriteString("    echo 'Kernel headers for running kernel are outdated. Run: apt-get install -y linux-image-amd64 linux-headers-amd64 && reboot, then re-run this script.'\n")
	b.WriteString("    exit 1\n")
	b.WriteString("  fi\n")
	b.WriteString("  apt-get install -y -qq \"linux-headers-$(uname -r)\" dkms build-essential git pkg-config iproute2 iptables\n")
	b.WriteString("  if ! command -v awg >/dev/null 2>&1; then\n")
	b.WriteString("    rm -rf /tmp/awg-tools && git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-tools.git /tmp/awg-tools\n")
	b.WriteString("    make -C /tmp/awg-tools/src -j\"$(nproc)\" && make -C /tmp/awg-tools/src install\n")
	b.WriteString("  fi\n")
	b.WriteString("  if ! modprobe amneziawg 2>/dev/null; then\n")
	b.WriteString("    rm -rf /tmp/awg-kmod && git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-linux-kernel-module.git /tmp/awg-kmod\n")
	b.WriteString("    mkdir -p /usr/src/amneziawg-1.0.0 && cp -r /tmp/awg-kmod/src/* /usr/src/amneziawg-1.0.0/\n")
	b.WriteString("    ln -sfn \"/lib/modules/$(uname -r)/build\" /usr/src/amneziawg-1.0.0/kernel\n")
	b.WriteString("    dkms remove -m amneziawg -v 1.0.0 --all 2>/dev/null || true\n")
	b.WriteString("    dkms add -m amneziawg -v 1.0.0 && dkms build -m amneziawg -v 1.0.0 && dkms install -m amneziawg -v 1.0.0\n")
	b.WriteString("    modprobe amneziawg\n")
	b.WriteString("  fi\n")
	b.WriteString("fi\n")
	b.WriteString("mkdir -p /etc/amnezia/amneziawg && chmod 700 /etc/amnezia/amneziawg\n")
	b.WriteString(fmt.Sprintf("CONF=\"/etc/amnezia/amneziawg/%s.conf\"\n", iface))
	if mode == "inplace" {
		b.WriteString(fmt.Sprintf("systemctl stop awg-quick@%s 2>/dev/null || true\n", iface))
		b.WriteString("[ -f \"$CONF\" ] && cp -a \"$CONF\" \"${CONF}.legacy.$(date +%s).bak\"\n")
	} else {
		b.WriteString("[ -f \"$CONF\" ] && { echo \"$CONF already exists — choose another interface name\"; exit 1; }\n")
	}
	b.WriteString("PRIV=$(awg genkey)\n")
	b.WriteString("WAN=$(ip route show default | awk '/default/ {print $5; exit}')\n")
	b.WriteString("cat > \"$CONF\" <<EOF\n[Interface]\n")
	b.WriteString("PrivateKey = ${PRIV}\n")
	b.WriteString(fmt.Sprintf("Address = %s.1/24\n", subnet))
	b.WriteString(fmt.Sprintf("ListenPort = %d\n", listenPort))
	b.WriteString("Jc = 6\nJmin = 10\nJmax = 50\n")
	b.WriteString("S1 = 12\nS2 = 12\nS3 = 12\nS4 = 12\n")
	b.WriteString("H1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n")
	b.WriteString("HeaderProtectionKey = " + hpk + "\n")
	b.WriteString("RekeyAfterTime = 100-120\nRekeyTimeout = 3-7\nRejectAfterTime = 150-180\n")
	b.WriteString("KeepaliveTimeout = 5-15\nMaxHandshakeAttempts = 15-20\n")
	b.WriteString("RandomTrailers = on\nDisableCookies = on\n")
	b.WriteString(i1Line)
	b.WriteString(fmt.Sprintf("PostUp = iptables -A FORWARD -i %%i -j ACCEPT; iptables -A FORWARD -o %%i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -A POSTROUTING -s %s.0/24 -o ${WAN} -j MASQUERADE\n", subnet))
	b.WriteString(fmt.Sprintf("PostDown = iptables -D FORWARD -i %%i -j ACCEPT; iptables -D FORWARD -o %%i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -D POSTROUTING -s %s.0/24 -o ${WAN} -j MASQUERADE\n", subnet))
	b.WriteString("EOF\nchmod 600 \"$CONF\"\n")
	b.WriteString("sysctl -w net.ipv4.ip_forward=1 >/dev/null\n")
	b.WriteString(fmt.Sprintf("systemctl enable --now awg-quick@%s\n", iface))
	b.WriteString("[ \"${NEZIA_AGENT_SELF_EXEC:-0}\" = \"1\" ] || systemctl restart nezia-agent 2>/dev/null || true\n")
	b.WriteString(fmt.Sprintf("echo 'OK: AWG 3.1+ Mode A interface %s is up on UDP/%d. Return to Nezia WebUI to migrate peers.'\n", iface, listenPort))

	return &AWG31UpgradePlan{
		Mode:                mode,
		InterfaceName:       iface,
		ListenPort:          listenPort,
		SubnetPrefix:        subnet,
		HeaderProtectionKey: hpk,
		I1:                  i1,
		Params:              params,
		Script:              b.String(),
		I1GeneratorURL:      AmneziaCPSDocsURL,
		I1Warning:           i1Warn,
	}, nil
}
