# Contributing to Nezia

Thank you for your interest in **Nezia** (`NeziaProject/nezia`)!

## Prerequisites

- **Go 1.27+** (`CGO_ENABLED=0` static builds)
- **Node.js 22+ & npm** (for the embedded Svelte 5 Web Admin Panel in `web/`)
- **[Task](https://taskfile.dev/)** (`go-task`) and **`golangci-lint` v2**

See the [Development Guide](docs/how-to/development.md) for full local setup details.

## Quick Setup

```bash
git clone https://github.com/NeziaProject/nezia.git
cd nezia

# Build embedded Svelte 5 WebUI -> internal/platform/webui/dist
task web:build

# Build static binaries (bin/nezia, bin/nezia-agent)
task build
```

## Quality Gates

Every Pull Request must pass all local checks before merge:

```bash
task lint         # golangci-lint v2 (0 issues)
task test         # go test -race -cover ./... (includes internal/meta AST guards)
task web:check    # svelte-check + TypeScript strict
task web:test     # Vitest suite
task cross-check  # CGO_ENABLED=0 linux/amd64 + linux/arm64 compile check
task vulncheck    # govulncheck ./...
```

## Engineering Standards

- **Clean Architecture & Granularity:** enforced automatically by `internal/meta` AST tests (DIP boundaries, non-test Go files ≤ 250 lines, `AGPL-3.0-only` SPDX headers, `logfmt` structured logging, zero production mocks).
- **Zero-Exposure & Privilege Separation:** `nezia serve` runs unprivileged (`User=nezia`) with no `CAP_NET_ADMIN` or `docker.sock` access; VPN server private keys never enter SQLite.
- **Conventional Commits:** `feat(scope): ...`, `fix(scope): ...`, `docs(scope): ...`, `refactor(scope): ...`, `test(scope): ...`. Releases are cut from Git tags via GoReleaser.
- **Documentation & Localization:** English docs in `docs/` are the source of truth; WebUI RU/EN strings live in `web/src/lib/i18n.ts`.

## Project Layout

- `cmd/nezia/` — unified Control Plane (`serve`) and CLI (`bootstrap`, `status`, `doctor`, `backup`, `update`, `uninstall`).
- `cmd/nezia-agent/` — pull-only remote node agent sharing `internal/dataplane`.
- `internal/core/` — domain models, auth (`Argon2id`, `AES-256-GCM`, `TOTP`), VPN config/URI renderers, `/sub` delivery, fleet orchestration, and store interfaces.
- `internal/dataplane/` — 3-tier dataplane (`kernel`, `userspace`, `docker` `Nezia Lite`), `/agent/v1` client, L4 `nftables` relay, and host/protocol auditor.
- `internal/platform/` — SQLite (WAL) store, HTTP/TLS/mTLS/SSE API, embedded WebUI, PKI, and optional in-process Telegram bot.
- `internal/meta/` — AST architecture & hygiene guards.
- `web/` — Svelte 5 (Runes) + Progressive PWA frontend.

## Code of Conduct & License

Please follow the [Code of Conduct](CODE_OF_CONDUCT.md). By contributing, you agree that your contributions are licensed under **GNU AGPL-3.0-only** (see [LICENSE](LICENSE)).
