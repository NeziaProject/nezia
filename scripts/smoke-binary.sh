#!/usr/bin/env bash
set -euo pipefail

BIN_DIR="${1:-bin}"

for bin in "${BIN_DIR}/nezia" "${BIN_DIR}/nezia-agent"; do
  if [ ! -x "$bin" ]; then
    printf 'FAIL: binary %s not found or not executable\n' "$bin" >&2
    exit 1
  fi
  if command -v file >/dev/null 2>&1; then
    info="$(file "$bin")"
    if ! printf '%s' "$info" | grep -qiE 'statically linked|static-pie linked|Mach-O|PE32'; then
      printf 'FAIL: %s is not statically linked: %s\n' "$bin" "$info" >&2
      exit 1
    fi
  fi
  "$bin" version >/dev/null
done

"${BIN_DIR}/nezia" --help >/dev/null 2>&1 || true
printf 'OK: static binary smoke checks passed (%s)\n' "$BIN_DIR"
