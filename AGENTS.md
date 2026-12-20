# AGENTS.md — Nezia 2.0 Engineering Charter

> Canonical architectural invariants and contribution rules for **Nezia 2.0**
> (for both human contributors and AI coding agents). For operational usage and
> deployment workflows, see [`llms.txt`](llms.txt) and [`skills/nezia/SKILL.md`](skills/nezia/SKILL.md).

## Project Overview

| Key | Value |
| :--- | :--- |
| **Domain** | Self-hosted, zero-exposure VPN Control Plane & Security Auditor for **AmneziaWG 3.1+ Mode A** (and optional Xray Reality), with native **Amnis** router integration |
| **Tech Stack** | Go `1.27` (`CGO_ENABLED=0`), pure-Go SQLite (`modernc.org/sqlite`, WAL split pools), embedded Svelte 5 Progressive PWA (`//go:embed`, Vite 8, Vitest), optional in-process Telegram Bot (`github.com/go-telegram/bot`) |
| **Binaries** | `cmd/nezia` (unprivileged Control Plane + CLI + WebUI + Bot) and `cmd/nezia-agent` (pull-only edge agent sharing `internal/dataplane`) |
| **Dataplane Tiers** | `kernel` (Linux `amneziawg` DKMS) → `userspace` (`amneziawg-go` 3.1+) → `docker` (`Nezia Lite` with `Safe-Merge` & `D-47 docker-safe`) |
| **License** | `AGPL-3.0-only` (out-of-process plugin boundary per [ADR-0002](docs/adr/0002-core-license-and-plugin-boundary.md)) |

## Architectural & Security Invariants (AST-Enforced)

`internal/meta/architecture_test.go` enforces the following rules during `go test`:

1. **Clean Architecture DIP:** `internal/core/*` MUST NOT import `internal/platform/*`, `internal/dataplane/*`, `net/http`, or `database/sql`.
2. **File Granularity:** Every non-test `.go` file MUST be **≤ 250 lines** (target < 200). Decompose before crossing the limit.
3. **SPDX License Header:** Every `.go` file MUST start with `// SPDX-License-Identifier: AGPL-3.0-only`.
4. **Structured Logging (`logfmt`):** Use stdlib `log/slog` with `NewTextHandler` exclusively (`NewJSONHandler` is forbidden).
5. **No Production Mocks & Justified Lints:** Never place test mocks in production code, and attach an inline justification to every `//nolint:<linter>` directive.
6. **Privilege Separation:** `nezia serve` runs unprivileged (`User=nezia`, 0 `CAP_NET_ADMIN`, 0 `docker.sock`). Server VPN private keys stay strictly on dataplane hosts and never enter SQLite.
7. **Zero-Trust SQLite & Secrets:** Separate read/write pools (`MaxOpenConns(1)` writer + `BEGIN IMMEDIATE`), `AES-256-GCM` encryption at rest for sensitive settings/TOTP secrets, and fail-closed full Control Plane backups (`VACUUM INTO` + `master.key` + `pki/*`, optional Argon2id + AES-256-GCM).
8. **Tag-Only Versioning:** SemVer `v1.x.y` lives strictly in git tags injected via `-ldflags` into `internal/buildinfo` (zero hardcoded versions).
9. **Clean OSS Fixtures:** Never commit private domains, real IPs, keys, or credentials; use RFC 5737 test ranges (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`).
10. **Docs-Before-Release Gate:** Every feature commit or tagged OSS release MUST update user-facing and agent-facing docs (`README.md`, `README.ru.md`, `docs/`, `llms.txt`, `skills/nezia/SKILL.md`, `CHANGELOG.md`) and pass `npm --prefix docs run build` before tagging.

## Quality Gates (`Taskfile.yml`)

Run all checks before committing or opening a Pull Request:

```bash
task lint            # golangci-lint v2 (0 issues)
task test            # go test -race -cover ./... (includes internal/meta AST guards)
task build           # CGO_ENABLED=0 build cmd/nezia + cmd/nezia-agent
task cross-check     # linux/amd64 + linux/arm64 compile sanity check
task web:check       # svelte-check + TypeScript strict
task web:test        # Vitest frontend tests
task web:build       # Vite 8 Svelte 5 bundle -> internal/platform/webui/dist
task vulncheck       # govulncheck ./...
```

## Documentation Index

- [Getting Started (EN)](docs/how-to/getting-started.md) · [Быстрый старт (RU)](docs/how-to/getting-started.ru.md)
- [Architecture (Nezia 2.0)](docs/explanation/architecture.md) · [ADR-0011](docs/adr/0011-nezia-v2-unified-go-svelte-sqlite.md) · [ADR Index](docs/adr/index.md)
- [Deployment Guide](docs/how-to/deployment.md) · [Development Guide](docs/how-to/development.md) · [Testing Philosophy](docs/explanation/testing.md)
- [AI Agent Index](llms.txt) · [AI Agent Skill](skills/nezia/SKILL.md)
