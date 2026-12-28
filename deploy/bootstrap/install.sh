#!/usr/bin/env bash
# Nezia 2.0 GitHub OSS One-Command Installer (ADR-0011).
# Downloads verified static binaries from GitHub Releases, validates SHA-256
# against checksums.txt, installs /usr/local/bin/nezia (or nezia-agent), and
# launches `nezia bootstrap` (unless --no-bootstrap or --agent-only is passed).
#
# Usage (works on minimal Debian/Ubuntu without curl or sudo):
#   wget -qO- https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | bash
# Or with curl / non-root sudo:
#   curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
#     | sudo bash -s -- [--lite] [--domain vpn.example.com]
set -euo pipefail

REPO="${NEZIA_REPO:-NeziaProject/nezia}"
VERSION="${NEZIA_VERSION:-latest}"
API_BASE="${NEZIA_GITHUB_API:-https://api.github.com}"
DL_BASE="${NEZIA_GITHUB_DL:-https://github.com}"

AGENT_ONLY=0
HAS_CP_URL=0
NO_BOOTSTRAP=0
NON_INTERACTIVE=0
PASS_ARGS=()

for arg in "$@"; do
    case "$arg" in
        --agent-only) AGENT_ONLY=1; PASS_ARGS+=("$arg") ;;
        --cp-url|--cp-url=*) HAS_CP_URL=1; PASS_ARGS+=("$arg") ;;
        --no-bootstrap) NO_BOOTSTRAP=1 ;;
        --non-interactive) NON_INTERACTIVE=1; PASS_ARGS+=("$arg") ;;
        *) PASS_ARGS+=("$arg") ;;
    esac
done

if [ "$(id -u)" -ne 0 ]; then
    echo "ERROR: please run as root (e.g. wget -qO- ... | sudo bash)" >&2
    exit 1
fi

ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64) GOARCH="amd64" ;;
    aarch64|arm64) GOARCH="arm64" ;;
    *)
        echo "ERROR: unsupported architecture: $ARCH" >&2
        exit 1
        ;;
esac

if ! command -v curl >/dev/null 2>&1; then
    if command -v apt-get >/dev/null 2>&1; then
        echo "==> Installing curl + ca-certificates..."
        DEBIAN_FRONTEND=noninteractive apt-get update -qq
        DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y -q curl ca-certificates
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache curl ca-certificates
    fi
fi

for bin in curl tar sha256sum; do
    if ! command -v "$bin" >/dev/null 2>&1; then
        echo "ERROR: required command '$bin' not found" >&2
        exit 1
    fi
done

BIN_NAME="nezia"
if [ "$AGENT_ONLY" -eq 1 ] && [ "$HAS_CP_URL" -eq 0 ]; then
    BIN_NAME="nezia-agent"
fi

TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

if [ "$VERSION" = "latest" ]; then
    REL_URL="${API_BASE}/repos/${REPO}/releases/latest"
    echo "==> Resolving ${BIN_NAME} release (${REPO} ${VERSION}, linux/${GOARCH})..."
    REL_JSON="$(curl --proto '=https' --tlsv1.2 -fsSL -H 'Accept: application/vnd.github+json' "$REL_URL" 2>/dev/null || true)"
    if [ -z "$REL_JSON" ]; then
        echo "==> No GA release yet; falling back to latest pre-release..."
        REL_URL="${API_BASE}/repos/${REPO}/releases?per_page=1"
        REL_JSON="$(curl --proto '=https' --tlsv1.2 -fsSL -H 'Accept: application/vnd.github+json' "$REL_URL")"
    fi
else
    REL_URL="${API_BASE}/repos/${REPO}/releases/tags/${VERSION}"
    echo "==> Resolving ${BIN_NAME} release (${REPO} ${VERSION}, linux/${GOARCH})..."
    REL_JSON="$(curl --proto '=https' --tlsv1.2 -fsSL -H 'Accept: application/vnd.github+json' "$REL_URL")"
fi
TAG="$(printf '%s' "$REL_JSON" | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"' | head -n 1 | sed -E 's/.*"([^"]+)"/\1/')"
if [ -z "$TAG" ]; then
    echo "ERROR: failed to resolve release tag from ${REL_URL}" >&2
    exit 1
fi

VER_NO_V="${TAG#v}"
ASSET_NAME="${BIN_NAME}_${VER_NO_V}_linux_${GOARCH}.tar.gz"
ASSET_URL="${DL_BASE}/${REPO}/releases/download/${TAG}/${ASSET_NAME}"
CHECKSUMS_URL="${DL_BASE}/${REPO}/releases/download/${TAG}/checksums.txt"

echo "==> Downloading ${ASSET_NAME} (${TAG})..."
curl --proto '=https' --tlsv1.2 -fsSL "$ASSET_URL" -o "${TMPDIR}/${ASSET_NAME}"
curl --proto '=https' --tlsv1.2 -fsSL "$CHECKSUMS_URL" -o "${TMPDIR}/checksums.txt"

echo "==> Verifying SHA-256 checksum (fail-closed)..."
(
    cd "$TMPDIR"
    WANT_SUM="$(awk -v f="$ASSET_NAME" '$2 == f || $2 == "*"f' checksums.txt)"
    if [ -z "$WANT_SUM" ]; then
        echo "ERROR: SHA-256 checksum entry for ${ASSET_NAME} not found in checksums.txt" >&2
        exit 1
    fi
    printf '%s\n' "$WANT_SUM" | sha256sum -c -
)

tar -xzf "${TMPDIR}/${ASSET_NAME}" -C "$TMPDIR"
BIN_PATH="$(find "$TMPDIR" -maxdepth 2 -type f -name "$BIN_NAME" | head -n 1)"
if [ -z "$BIN_PATH" ]; then
    echo "ERROR: ${BIN_NAME} binary not found inside archive" >&2
    exit 1
fi

install -m 0755 "$BIN_PATH" "/usr/local/bin/${BIN_NAME}"
echo "==> Installed /usr/local/bin/${BIN_NAME} (${TAG})"

if [ "$AGENT_ONLY" -eq 1 ] && [ "$HAS_CP_URL" -eq 0 ]; then
    # Keep legacy package path (/usr/bin/nezia-agent) in sync if present or referenced by systemd.
    if [ -f /usr/bin/nezia-agent ] || (command -v systemctl >/dev/null 2>&1 && systemctl show -p ExecStart nezia-agent 2>/dev/null | grep -q '/usr/bin/nezia-agent'); then
        install -m 0755 "$BIN_PATH" /usr/bin/nezia-agent
        echo "==> Synced /usr/bin/nezia-agent (${TAG})"
    fi
    exit 0
fi

if [ "$NO_BOOTSTRAP" -eq 1 ]; then
    exit 0
fi

if [ "$NON_INTERACTIVE" -eq 0 ] && [ ! -t 0 ] && [ -r /dev/tty ]; then
    exec /usr/local/bin/nezia bootstrap "${PASS_ARGS[@]}" </dev/tty
fi

exec /usr/local/bin/nezia bootstrap "${PASS_ARGS[@]}"
