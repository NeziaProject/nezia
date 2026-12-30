// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"fmt"
	"strings"
)

// writeAWGConfAndStart renders [Interface] strictly from params (single source of truth),
// sets server MTU=1340, persists ip_forward=1, and installs a native nftables (with iptables fallback)
// PostUp/PostDown hook with bidirectional TCP MSS clamping and forward-drop compatibility (H-02, H-07).
func writeAWGConfAndStart(b *strings.Builder, mode, engine, iface, subnet string, listenPort int, params map[string]string) {
	b.WriteString("mkdir -p /etc/amnezia/amneziawg && chmod 700 /etc/amnezia/amneziawg\n")
	fmt.Fprintf(b, "CONF=\"/etc/amnezia/amneziawg/%s.conf\"\n", iface)
	fmt.Fprintf(b, "HOOK=\"/etc/amnezia/amneziawg/.nezia-%s-fw.sh\"\n", iface)
	if mode == "inplace" {
		fmt.Fprintf(b, "systemctl stop awg-quick@%s 2>/dev/null || true\n", iface)
		b.WriteString("[ -f \"$CONF\" ] && cp -a \"$CONF\" \"${CONF}.legacy.$(date +%s).bak\"\n")
	} else {
		b.WriteString("[ -f \"$CONF\" ] && { echo \"$CONF already exists — choose another interface name\"; exit 1; }\n")
	}

	writeAWGFirewallHook(b)

	b.WriteString("PRIV=$(awg genkey)\n")
	// Write PrivateKey separately, then append all remaining params via quoted heredoc <<'EOF'
	// so bash never expands $(), backticks, or ${...} inside I1 or other params (C-02).
	b.WriteString("printf '[Interface]\\nPrivateKey = %s\\n' \"$PRIV\" > \"$CONF\"\n")
	b.WriteString("cat >> \"$CONF\" <<'EOF'\n")
	fmt.Fprintf(b, "Address = %s.1/24\n", subnet)
	fmt.Fprintf(b, "ListenPort = %d\n", listenPort)
	fmt.Fprintf(b, "MTU = %d\n", DefaultServerMTU)
	for _, k := range orderedServerAWGParamKeys {
		if v := strings.TrimSpace(params[k]); v != "" {
			fmt.Fprintf(b, "%s = %s\n", k, v)
		}
	}
	fmt.Fprintf(b, "PostUp = %s up %%i %s.0/24\n", "/etc/amnezia/amneziawg/.nezia-"+iface+"-fw.sh", subnet)
	fmt.Fprintf(b, "PostDown = %s down %%i %s.0/24\n", "/etc/amnezia/amneziawg/.nezia-"+iface+"-fw.sh", subnet)
	b.WriteString("EOF\nchmod 600 \"$CONF\"\n")

	// Persist net.ipv4.ip_forward=1 across reboots (H-07).
	b.WriteString("mkdir -p /etc/sysctl.d\n")
	b.WriteString("printf 'net.ipv4.ip_forward=1\\n' > /etc/sysctl.d/99-nezia-forward.conf\n")
	b.WriteString("sysctl -w net.ipv4.ip_forward=1 >/dev/null\n")
	fmt.Fprintf(b, "systemctl enable awg-quick@%s\n", iface)
	fmt.Fprintf(b, "systemctl restart awg-quick@%s\n", iface)
	b.WriteString("[ \"${NEZIA_AGENT_SELF_EXEC:-0}\" = \"1\" ] || systemctl restart nezia-agent 2>/dev/null || true\n")
	fmt.Fprintf(b, "echo 'OK: AWG 3.1+ Mode A (%s) interface %s is up on UDP/%d.'\n", engine, iface, listenPort)
}

func writeAWGFirewallHook(b *strings.Builder) {
	b.WriteString(`cat > "$HOOK" <<'FWHOOK'
#!/usr/bin/env bash
set -euo pipefail
ACT="${1:-}"
IFACE="${2:-}"
SUBNET="${3:-}"
TBL="nezia_awg_${IFACE//-/_}"
CMT="nezia-awg-${IFACE}"
WAN="$(ip -4 route show default | awk '/default/ {for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"

cleanup_ext_drop() {
  local fam tbl ch h
  nft -a list ruleset 2>/dev/null | awk -v cmt="$CMT" '
    /^table / { fam=$2; tbl=$3 }
    /^[[:space:]]*chain / { ch=$2 }
    index($0, cmt) > 0 && /# handle [0-9]+/ {
      for (i=1; i<=NF; i++) if ($i=="handle") print fam, tbl, ch, $(i+1)
    }
  ' | while read -r fam tbl ch h; do
    nft delete rule "$fam" "$tbl" "$ch" handle "$h" 2>/dev/null || true
  done
}

allow_ext_drop() {
  local fam tbl ch
  nft list ruleset 2>/dev/null | awk '
    /^table / { fam=$2; tbl=$3; in_ch=0; has_fwd=0; has_drop=0 }
    /^[[:space:]]*chain / { ch=$2; in_ch=1; has_fwd=0; has_drop=0 }
    in_ch && /type filter hook forward/ { has_fwd=1 }
    in_ch && /policy drop/ { has_drop=1 }
    in_ch && /^[[:space:]]*}/ {
      if (has_fwd && has_drop && (fam=="inet" || fam=="ip") && tbl !~ /^nezia_/) print fam, tbl, ch
      in_ch=0
    }
  ' | while read -r fam tbl ch; do
    nft insert rule "$fam" "$tbl" "$ch" meta mark 0x4e5a accept comment "\"${CMT}\"" 2>/dev/null || true
  done
}

if command -v nft >/dev/null 2>&1; then
  if [ "$ACT" = "up" ]; then
    cleanup_ext_drop
    FWD_OUT=""
    [ -n "$WAN" ] && FWD_OUT="oifname \"${WAN}\" "
    nft -f - <<NFT
table inet ${TBL}
delete table inet ${TBL}
table inet ${TBL} {
  chain forward {
    type filter hook forward priority -5; policy accept;
    iifname "${IFACE}" ${FWD_OUT}meta mark set 0x4e5a accept
    oifname "${IFACE}" ct state established,related meta mark set 0x4e5a accept
  }
  chain mangle_forward {
    type filter hook forward priority mangle; policy accept;
    iifname "${IFACE}" tcp flags syn tcp option maxseg size set rt mtu
    oifname "${IFACE}" tcp flags syn tcp option maxseg size set rt mtu
  }
  chain postrouting {
    type nat hook postrouting priority srcnat; policy accept;
    ip saddr ${SUBNET} oifname "${WAN}" masquerade
  }
}
NFT
    allow_ext_drop
  elif [ "$ACT" = "down" ]; then
    cleanup_ext_drop
    nft delete table inet "${TBL}" 2>/dev/null || true
  fi
  exit 0
fi

if [ "$ACT" = "up" ]; then
  iptables -C FORWARD -i "$IFACE" -j ACCEPT 2>/dev/null || iptables -A FORWARD -i "$IFACE" -j ACCEPT
  iptables -C FORWARD -o "$IFACE" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT 2>/dev/null || iptables -A FORWARD -o "$IFACE" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
  iptables -t mangle -C FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || iptables -t mangle -A FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
  iptables -t mangle -C FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || iptables -t mangle -A FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
  iptables -t nat -C POSTROUTING -s "$SUBNET" -o "$WAN" -j MASQUERADE 2>/dev/null || iptables -t nat -A POSTROUTING -s "$SUBNET" -o "$WAN" -j MASQUERADE
elif [ "$ACT" = "down" ]; then
  iptables -D FORWARD -i "$IFACE" -j ACCEPT 2>/dev/null || true
  iptables -D FORWARD -o "$IFACE" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT 2>/dev/null || true
  iptables -t mangle -D FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || true
  iptables -t mangle -D FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || true
  iptables -t nat -D POSTROUTING -s "$SUBNET" -o "$WAN" -j MASQUERADE 2>/dev/null || true
fi
FWHOOK
chmod 700 "$HOOK"
`)
}
