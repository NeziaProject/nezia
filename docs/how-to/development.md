---
status: active
version: 2.0
type: guide
context: local-development
tags: [development, go, svelte, sqlite, taskfile, testing]
last_audit: 2026-12-19
---

# Development Guide (Nezia 2.0)

How to set up a local Nezia 2.0 development environment.

## Contents

- [Prerequisites](#prerequisites)
- [Setup & Build](#setup--build)
- [Quality Gates](#quality-gates)
- [Project Layout](#project-layout)
- [Versioning & Commits](#versioning--commits)

## Prerequisites

- **Go 1.27+** (`CGO_ENABLED=0` static builds).
- **Node.js 22+ & npm** (for the Svelte 5 Web Admin Panel in `web/`).
- **[Task](https://taskfile.dev/)** (`go-task`) and **`golangci-lint` v2**.
- **Git**.

## Setup & Build

```bash
git clone https://github.com/NeziaProject/nezia.git
cd nezia

# Build embedded Svelte 5 WebUI -> internal/platform/webui/dist
task web:build

# Build static binaries (bin/nezia, bin/nezia-agent)
task build
```

For fast frontend iteration with hot reload:

```bash
cd web && npm ci && npm run dev
```

## Quality Gates

Run all local checks before opening a Pull Request:

```bash
task lint         # golangci-lint v2 (0 issues)
task test         # go test -race -cover ./... (includes internal/meta AST guards)
task web:check    # svelte-check + TypeScript strict
task web:test     # Vitest suite
task cross-check  # CGO_ENABLED=0 linux/amd64 + linux/arm64 compile check
task vulncheck    # govulncheck ./...
```

## Project Layout

- `cmd/nezia/` — unified Control Plane (`serve`) and CLI (`bootstrap`, `status`, `doctor`, `migrate-pg`, `enrol-ssh`, `uninstall`, `update`).
- `cmd/nezia-agent/` — lightweight pull-only edge agent sharing `internal/dataplane`.
- `internal/core/` — pure domain models, auth (`Argon2id`, `AES-256-GCM`, `TOTP`), VPN config/URI renderers, `/sub` delivery, transit/ULM 2.0, fleet orchestration, and store interfaces.
- `internal/dataplane/` — 3-tier dataplane (`kernel`, `userspace`, `docker` `Nezia Lite`), `/agent/v1` client, L4 `nftables` relay, and host/protocol auditor.
- `internal/platform/` — SQLite (WAL) store, HTTP/TLS/mTLS/SSE API, embedded WebUI, PKI, Telegram bot, and v1 PG migrator.
- `internal/meta/` — AST guards enforcing Clean Architecture DIP, ≤ 250 lines/file granularity, `AGPL-3.0-only` SPDX headers, `logfmt` logging, and zero production mocks.
- `web/` — Svelte 5 (Runes) + Scoped CSS + Progressive PWA frontend.

## Versioning & Commits

- **Tag-only SemVer (`v2.x.y`):** injected via `-ldflags` into `internal/buildinfo`; never hardcode versions in source files.
- **Conventional Commits:** `feat(...)`, `fix(...)`, `docs(...)`, `refactor(...)`, `test(...)`.
