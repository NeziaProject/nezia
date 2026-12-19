---
status: active
version: 3.0
type: concept
context: testing-philosophy
tags: [testing, go, vitest, race, ast, hermetic]
last_audit: 2026-12-19
---

# Testing Philosophy (Nezia 2.0)

Nezia 2.0 tests are **hermetic, deterministic, and race-checked** (`go test -race ./...`).
Tests never touch production hosts, live Telegram APIs, or external networks.

## Running Tests

```bash
task test       # go test -v -race -cover ./... (all Go packages + AST guards)
task meta       # internal/meta architectural & SPDX guards only
task web:check  # svelte-check + TypeScript strict
task web:test   # Vitest frontend unit tests
```

## Layers & Test Harnesses

- **Pure Domain & Crypto (`internal/core/*`):** table-driven parallel unit tests
  covering Argon2id, AES-256-GCM sealing, RFC 6238 TOTP, AWG 3.1+ config/URI
  rendering, cascade relay transforms, IPAM, and ULM 2.0 manifest SHA-256 checks.
- **SQLite Concurrency (`internal/platform/sqlite`):** real in-memory `:memory:`
  SQLite with embedded migrations, concurrent `BEGIN IMMEDIATE` stress tests
  (setup tokens, TOTP replay, generation bumps), hot `VACUUM INTO` backup
  round-trips, and calendar-month traffic aggregation.
- **HTTP API & `/agent/v1` (`internal/platform/httpapi`):** `httptest.Server`
  end-to-end tests covering `/setup`, CSRF, TOTP, `/agent/v1` wire parity,
  monotonic traffic deltas, snapshot throttling, `/sub/<token>` JSON v2 + `304`,
  and fake-SSH TOFU probe/bootstrap flows.
- **Telegram Bot (`internal/platform/tgbot`):** mock Bot API HTTP server testing
  live reload, token redaction, Web OTP anti-CSRF, and user request workflows.
- **Architecture Guards (`internal/meta`):** AST tests validating Clean
  Architecture DIP, ≤ 250 lines/file granularity, `AGPL-3.0-only` headers,
  `logfmt`-only logging, and zero production mocks.
- **WebUI (`web/`):** strict `svelte-check` and Vitest unit tests.
