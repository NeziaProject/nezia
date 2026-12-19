---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, v2, go, sqlite, svelte, pwa, dataplane, license, ci]
last_audit: 2026-12-18
---

# ADR-0011: Nezia 2.0 — Unified Go + SQLite + Svelte 5 Architecture & 3-Tier Dataplane

- **Status:** Accepted (2026-12-18)
- **Supersedes (partially):** [ADR-0004](0004-repository-topology.md) (single monorepo license), [ADR-0008](0008-web-admin-panel-and-auth.md) (React/Caddy runtime), [ADR-0009](0009-vds-onboarding-and-day1-access.md) (Docker Compose all-in-one default)
- **Preserves:** [ADR-0002](0002-core-license-and-plugin-boundary.md) (AGPL-3.0 + out-of-process plugins), [ADR-0005](0005-node-agent-contract.md) (`/agent/v1` pull-only contract), [ADR-0006](0006-onboarding-and-administration-model.md) (one-shot SSH, SaaS seams), [ADR-0007](0007-container-images-and-xray-protocol-strategy.md) (`Nezia Lite` adoption), [ADR-0010](0010-day2-relay-and-smart-entry.md) (Day-2 L4 Relay & Smart Entry)

## Context

Nezia 1.x validated the full product scope (Web Admin Panel, pull-only fleet agents, Day-2 L4 Relays, Smart Entry, `/sub/<token>` delivery, and D-47/D-50 security audits) across 3 production nodes (`entry-1`, `eu-exit-1`, `eu-relay-1`). However, the v1 runtime stack (Python 3.13 API + Python Telegram Bot + PostgreSQL 17 + Caddy + React container + separate Go `nezia-agent` repo) imposes high operational weight for single-VDS self-hosters (~250–350 MB RAM, 4–5 containers, Docker-vs-nftables friction, and cross-repo release coordination).

Simultaneously, `Amnis` proved that a single Go `1.27` static binary with an embedded Svelte 5 SPA, AST-enforced Clean Architecture, and GitHub-native GoReleaser v2 CI delivers superior reliability, ~15–40 MB RAM footprint, and instant zero-dependency deployment.

## Decision

### 1. Unified Go `1.27` Monorepo & Single `AGPL-3.0-only` License

- Freeze the Python/React/PostgreSQL codebase on branch/tag `v1-legacy` and build **Nezia 2.0** in branch `v2` (merging into `main` only after full production migration verification).
- Single Go module (`github.com/NeziaProject/nezia`, `CGO_ENABLED=0`), single `LICENSE` (`AGPL-3.0-only`, unified SPDX header across all source files), and a single SemVer release tag (`v2.x.y`, injected via `-ldflags` — zero hardcoded versions).
- Two compiled binaries from one shared codebase:
  - **`cmd/nezia`** — full Control Plane (`serve`), local/remote CLI (`bootstrap`, `uninstall`, `doctor`, `status`, `setup-token`, `migrate-pg`, `update`), embedded Svelte 5 WebUI, built-in TLS/ACME/mTLS listeners, SQLite storage, and built-in Telegram Bot (`github.com/go-telegram/bot`, zero transitive dependencies, live toggle from Settings).
  - **`cmd/nezia-agent`** — lightweight pull-only edge binary for remote fleet/relay/entry nodes sharing `internal/dataplane`.
- Open-Core monetization (ADR-0002) remains strictly **out-of-process** via `internal/core/plugins` webhooks/API, preserving full compatibility with `AGPL-3.0-only`.

### 2. Privilege Separation (Zero-Trust + Uniform ADR-0005)

- On single-VDS deployments, `nezia` installs two isolated `systemd` units backed by the same binary:
  - `nezia.service` (`nezia serve`): runs as unprivileged user `nezia` (no `root`, no `CAP_NET_ADMIN`, no `docker.sock`); hosts HTTP/TLS/mTLS, Svelte 5 WebUI, SQLite, and Telegram Bot.
  - `nezia-agent.service` (`nezia agent`): holds minimal network/Docker capabilities and pulls desired-state from `nezia serve` over a local Unix socket / loopback using the exact `/agent/v1` contract (ADR-0005).
- Server VPN private keys never enter SQLite or the unprivileged Management Plane process.

### 3. Embedded SQLite (WAL) with Clean Store Boundary & Zero-Loss Migration

- Replace PostgreSQL with pure-Go `modernc.org/sqlite` (zero CGO) behind narrow repository interfaces (`internal/core/store`), retaining a clean seam for a future SaaS `pgx` adapter.
- Concurrency invariants: split read-only pool (WAL) + single-writer pool (`MaxOpenConns(1)`), `BEGIN IMMEDIATE` for IPAM allocation / `bump_generation` / TOTP replay / one-time setup tokens, `foreign_keys=ON`, `busy_timeout=5000`, `AES-256-GCM` encryption at rest for `totp_secret` and sensitive credentials, and hot online backups via `VACUUM INTO`.
- `users.id` uses UUID as primary key from Day 0 (completing N1.3 CP-C/D); `Node.owner_id` is reserved for future multi-tenant SaaS (ADR-0006 §4).
- `nezia migrate-pg` migrates live v1 PostgreSQL 17 databases (preserving `Argon2id` password hashes, `agent_token_hash`, peers, generations, relays, traffic history, and audit logs) with zero client disruption.

### 4. Three-Tier Dataplane & `Nezia Lite` ("Step 0")

- Unified `dataplane.Driver` with automatic engine selection on greenfield installs:
  1. **Host Kernel AWG 3.1+ Mode A (`kernel`):** native `amneziawg` DKMS/module + clean `nftables` + multi-interface support.
  2. **Host Userspace (`userspace`):** automatic fallback to static `amneziawg-go` 3.1+ under `systemd` (zero Docker, works on OpenVZ/LXC and custom cloud kernels).
  3. **Docker Adapter (`docker`):** fallback container mode and zero-downtime **`Nezia Lite` (`--lite` / `--adopt`)** over native `amnezia-awg`/`awg2`/`awg3`/`amnezia-xray` containers, featuring **`Safe-Merge`** (imports externally added peers instead of pruning them), **`D-47 docker-safe`** nftables rules, pre-reconcile backups, and clean `nezia uninstall --keep-vpn`.

### 5. Svelte 5 + Scoped CSS + Progressive PWA & `Amnis` Ecosystem Integration

- Full-featured Admin Web Panel rebuilt in **Svelte 5 (Runes) + TypeScript strict + Scoped CSS + `tokens.css`** (Vite 6, `npm`, `//go:embed`), aligned visually and architecturally with `Amnis` (`Obsidian & Gold × Amnis`, Dark/Light/Auto, RU/EN, live SSE stream, Mobile-First Bottom Sheets & Tab Bar).
- **Progressive PWA:** installable standalone App Shell works everywhere (including VPN-First `tls internal`); Service Worker activates safely on trusted HTTPS (`--domain` / `localhost` / future `*.nodes.nezia.dev`) and caches static assets only (`/api/*` and `/sub/*` remain strictly `NetworkOnly`).
- Built-in **Amnis integration:** `device_type=router` peers (`MTU=1340`, `Keepalive=25`, `cascade` URI mode, optional `Routed LAN CIDR` for `AMNIS_S2S`), `/sub/<token>` JSON v2 route/relay contract, and `Amnis ULM 2.0` OTA list feed support for Smart Entry.

### 6. GitHub-Native CI/CD & Quality Gates (Aligned with `Amnis`)

- Clean OSS hygiene from commit 1 on `v2` (zero private domains/IPs; RFC 5737 test fixtures; `.gitleaks.toml`).
- AST tests in `internal/meta/` enforce Clean Architecture DIP, ≤ 250 lines/file granularity, `AGPL-3.0-only` SPDX headers, `logfmt`-only logging, and zero production mocks.
- GitHub Actions (`ci.yml`, `release.yml`) with `golangci-lint v2`, `go test -race`, `govulncheck`, `gitleaks`, Svelte 5 `svelte-check`/`vitest`, GoReleaser v2, Keyless Sigstore Cosign, and SPDX SBOMs.

## Consequences

- **Positive:** 6–10x lower RAM footprint (~25–45 MB vs ~300 MB), zero external PostgreSQL/Caddy/Docker dependencies on standard VDS installs, unified Go/Svelte skill & CI surface with `Amnis`, stronger privilege separation, and zero-fear `Nezia Lite` adoption.
- **Negative / Trade-offs:** Multi-phase rewrite before merging `v2` into `main`; mitigated by keeping `v1-legacy` intact, maintaining 100% wire compatibility with `/agent/v1`, and validating `migrate-pg` on a copy of live production data before cutover.
