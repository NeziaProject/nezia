#!/usr/bin/env bash
set -euo pipefail

MAX_LINES="${MAX_LINES:-250}"
failed=0

while IFS= read -r -d '' file; do
  lines="$(wc -l < "$file")"
  if [ "$lines" -gt "$MAX_LINES" ]; then
    printf 'FAIL [GRANULARITY]: %s has %d lines (limit %d)\n' "$file" "$lines" "$MAX_LINES" >&2
    failed=1
  fi
done < <(find cmd internal -type f -name '*.go' ! -name '*_test.go' -print0)

if [ "$failed" -ne 0 ]; then
  exit 1
fi
printf 'OK: all non-test Go files are <= %d lines\n' "$MAX_LINES"
