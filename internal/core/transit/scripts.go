// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package transit generates Day-2 Mode A L4 nftables Relay scripts and
// Mode B Smart Entry provisioning scripts integrated with Amnis ULM 2.0 (ADR-0010/0011).
package transit

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// AmnisULMFeedURL is the signed SHA-256 OTA list catalog shared with Amnis routers.
const AmnisULMFeedURL = "https://amnisproject.github.io/amnis/lists/manifest.json"

// RenderUnmanagedRelayScript generates an idempotent, forward-drop-safe Mode A L4 relay script.
func RenderUnmanagedRelayScript(proto string, listenPort int, targetHost string, targetPort int) (string, error) {
	if proto != "udp" && proto != "tcp" {
		return "", fmt.Errorf("%w: protocol must be udp or tcp", domain.ErrInvalidInput)
	}
	if listenPort < 1 || listenPort > 65535 || targetPort < 1 || targetPort > 65535 {
		return "", fmt.Errorf("%w: invalid relay ports", domain.ErrInvalidInput)
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(targetHost))
	if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
		return "", fmt.Errorf("%w: target host must be a routable IPv4", domain.ErrInvalidInput)
	}

	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
# Nezia 2.0 Mode A Lightweight L4 Relay (ADR-0010)
if [ "${1:-}" = "--uninstall" ]; then
  systemctl disable --now nezia-relay.service 2>/dev/null || true
  rm -f /etc/systemd/system/nezia-relay.service /etc/nftables.d/nezia-relay.nft
  nft delete table ip nezia_relay 2>/dev/null || true
  echo "Nezia L4 relay uninstalled cleanly."
  exit 0
fi
sysctl -w net.ipv4.ip_forward=1 >/dev/null
mkdir -p /etc/sysctl.d /etc/nftables.d
printf 'net.ipv4.ip_forward=1\n' > /etc/sysctl.d/99-nezia-forward.conf
cat <<'EOF' > /etc/nftables.d/nezia-relay.nft
table ip nezia_relay
delete table ip nezia_relay
table ip nezia_relay {
  chain d47_pre {
    type filter hook prerouting priority -150; policy accept;
    ip hdrlength != 5 drop
  }
  chain prerouting {
    type nat hook prerouting priority -101; policy accept;
    fib daddr type local %s dport %d counter dnat to %s:%d
  }
  chain postrouting {
    type nat hook postrouting priority 99; policy accept;
    ct status dnat ct original proto-dst %d ip daddr %s %s dport %d counter masquerade
  }
}
EOF
nft -f /etc/nftables.d/nezia-relay.nft
nft list ruleset 2>/dev/null | awk '
  /^table / { fam=$2; tbl=$3; in_ch=0; has_fwd=0; has_drop=0 }
  /^[[:space:]]*chain / { ch=$2; in_ch=1; has_fwd=0; has_drop=0 }
  in_ch && /hook forward/ { has_fwd=1 }
  in_ch && /policy drop/ { has_drop=1 }
  in_ch && /^[[:space:]]*}/ {
    if (has_fwd && has_drop && (fam=="inet" || fam=="ip")) print fam, tbl, ch
    in_ch=0
  }
' | while read -r fam tbl ch; do
  nft insert rule "$fam" "$tbl" "$ch" ct status dnat ip daddr %s %s dport %d counter accept comment '"nezia-relay-managed"' 2>/dev/null || true
done
cat <<'UNIT' > /etc/systemd/system/nezia-relay.service
[Unit]
Description=Nezia Mode A L4 nftables Relay
After=nftables.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/nftables.d/nezia-relay.nft

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload && systemctl enable nezia-relay.service
echo "Nezia L4 relay active: :%d/%s -> %s:%d"
`, proto, listenPort, addr.String(), targetPort, listenPort, addr.String(), proto, targetPort, addr.String(), proto, targetPort, listenPort, proto, addr.String(), targetPort), nil
}
