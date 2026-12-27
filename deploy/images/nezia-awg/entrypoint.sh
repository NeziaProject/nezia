#!/usr/bin/env bash
# Foreground entrypoint for nezia-awg (AmneziaWG 3.1 Mode A, ADR-0007).
# Streams amneziawg-go logs directly to stdout/stderr, applies awg0.conf via
# `awg setconf`, configures IPv4 NAT + MSS clamping, and cleans up on SIGTERM.
set -euo pipefail

IFACE="${AWG_INTERFACE:-awg0}"
CONF="${AWG_CONFIG:-/opt/amnezia/awg/${IFACE}.conf}"
MTU="${AWG_MTU:-1340}"

if [ ! -f "$CONF" ]; then
    echo "ERROR: AmneziaWG 3.1 config not found at $CONF" >&2
    exit 1
fi

if [ ! -c /dev/net/tun ]; then
    mkdir -p /dev/net
    mknod /dev/net/tun c 10 200 || true
    chmod 0666 /dev/net/tun || true
fi

# Extract Address and subnet from [Interface]
IFACE_ADDR="$(awk -F'=' '
    /^\[Interface\]/ { in_iface=1; next }
    /^\[/ { in_iface=0 }
    in_iface && $1 ~ /^[[:space:]]*Address[[:space:]]*$/ {
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", $2); print $2; exit
    }' "$CONF")"

if [ -z "$IFACE_ADDR" ]; then
    echo "ERROR: Missing Address= in $CONF" >&2
    exit 1
fi

DEFAULT_DEV="$(ip -4 route show default | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"
SUBNET_CIDR="${IFACE_ADDR%/*}"
SUBNET_NET="${SUBNET_CIDR%.*}.0/${IFACE_ADDR#*/}"

# Enable IPv4 forwarding if writable (host netns or privileged container)
sysctl -w net.ipv4.ip_forward=1 >/dev/null 2>&1 || true

# Clean any stale interface from a prior ungraceful exit
ip link del "$IFACE" 2>/dev/null || true
rm -f "/var/run/amneziawg/${IFACE}.sock" "/var/run/wireguard/${IFACE}.sock"

echo "[nezia-awg] Starting amneziawg-go v3.1 on interface ${IFACE} (${IFACE_ADDR}, out=${DEFAULT_DEV:-auto})"
amneziawg-go -f "$IFACE" &
AWG_PID=$!

cleanup() {
    echo "[nezia-awg] Stopping ${IFACE}..."
    if [ -n "$DEFAULT_DEV" ]; then
        iptables -t nat -D POSTROUTING -s "$SUBNET_NET" -o "$DEFAULT_DEV" -j MASQUERADE 2>/dev/null || true
        iptables -D FORWARD -i "$IFACE" -j ACCEPT 2>/dev/null || true
        iptables -D FORWARD -o "$IFACE" -m state --state RELATED,ESTABLISHED -j ACCEPT 2>/dev/null || true
        iptables -t mangle -D FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || true
        iptables -t mangle -D FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || true
    fi
    kill -TERM "$AWG_PID" 2>/dev/null || true
    wait "$AWG_PID" 2>/dev/null || true
    ip link del "$IFACE" 2>/dev/null || true
}
trap cleanup TERM INT EXIT

# Wait up to 10s for UAPI socket
for _ in $(seq 1 50); do
    if [ -S "/var/run/amneziawg/${IFACE}.sock" ] || [ -S "/var/run/wireguard/${IFACE}.sock" ]; then
        break
    fi
    if ! kill -0 "$AWG_PID" 2>/dev/null; then
        echo "ERROR: amneziawg-go exited prematurely" >&2
        wait "$AWG_PID"
        exit 1
    fi
    sleep 0.2
done

# Apply stripped AWG 3.1 config and bring up link
STRIPPED="$(mktemp)"
awg-quick strip "$CONF" > "$STRIPPED"
awg setconf "$IFACE" "$STRIPPED"
rm -f "$STRIPPED"

ip address replace "$IFACE_ADDR" dev "$IFACE"
ip link set mtu "$MTU" up dev "$IFACE"

# Idempotent NAT masquerade + forwarding + TCP MSS clamping
if [ -n "$DEFAULT_DEV" ]; then
    iptables -t nat -C POSTROUTING -s "$SUBNET_NET" -o "$DEFAULT_DEV" -j MASQUERADE 2>/dev/null \
        || iptables -t nat -A POSTROUTING -s "$SUBNET_NET" -o "$DEFAULT_DEV" -j MASQUERADE
    iptables -C FORWARD -i "$IFACE" -j ACCEPT 2>/dev/null \
        || iptables -A FORWARD -i "$IFACE" -j ACCEPT
    iptables -C FORWARD -o "$IFACE" -m state --state RELATED,ESTABLISHED -j ACCEPT 2>/dev/null \
        || iptables -A FORWARD -o "$IFACE" -m state --state RELATED,ESTABLISHED -j ACCEPT
    iptables -t mangle -C FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null \
        || iptables -t mangle -A FORWARD -i "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
    iptables -t mangle -C FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null \
        || iptables -t mangle -A FORWARD -o "$IFACE" -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
fi

echo "[nezia-awg] Interface ${IFACE} ready (AWG 3.1 Mode A)."
wait "$AWG_PID"
