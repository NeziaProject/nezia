---
status: active
version: 2.0
type: concept
context: system-architecture
tags: [architecture, go, sqlite, svelte, privilege-separation, design]
last_audit: 2026-12-19
---

# System Architecture (Nezia 2.0)

Nezia 2.0 is a unified, privilege-separated Go control plane with an embedded
Svelte 5 Progressive PWA and pure-Go SQLite (WAL) storage
([ADR-0011](../adr/0011-nezia-v2-unified-go-svelte-sqlite.md)).

## Contents

- [Components](#components)
- [Privilege Separation](#privilege-separation)
- [Storage & Encryption at Rest](#storage--encryption-at-rest)
- [Three-Tier Dataplane](#three-tier-dataplane)
- [Amnis Router & Transit Integration](#amnis-router--transit-integration)
- [Architecture Invariants (AST-Enforced)](#architecture-invariants-ast-enforced)

## Components

```mermaid
flowchart LR
    Admin["Admin Browser / PWA"] -->|HTTPS + HttpOnly Cookie + CSRF| Serve["nezia serve\n(Unprivileged · Go 1.27)"]
    Client["VPN Client / Amnis Router"] -->|GET /sub/<token> (JSON v2 + ETag)| Serve
    TG["Telegram (Optional)"] <-->|In-Process go-telegram/bot| Serve

    Serve -->|Split Read/Write WAL Pools| DB[(SQLite WAL)]
    LocalAgent["nezia agent (Local)"] -->|Unix Socket /agent/v1| Serve
    RemoteAgent["nezia-agent (Fleet / Relay / Entry)"] -->|TLS 1.3 mTLS /agent/v1| Serve
```

## Privilege Separation

- **`nezia serve`** runs as unprivileged user `nezia` (zero `CAP_NET_ADMIN`, zero
  `docker.sock`). It owns HTTP/TLS/ACME/mTLS listeners, the embedded Svelte 5
  SPA, SQLite, and the optional in-process Telegram bot.
- **`nezia agent` / `nezia-agent`** holds minimal network/Docker privileges and
  reconciles declarative desired state from `/agent/v1` ([ADR-0005](../adr/0005-node-agent-contract.md)).
- Server VPN private keys stay strictly on the dataplane host and never enter SQLite.

## Storage & Encryption at Rest

- **Pure-Go SQLite (`modernc.org/sqlite`, `CGO_ENABLED=0`):** split read-only
  pool (4 connections) and single-writer pool (`MaxOpenConns(1)`) with
  `BEGIN IMMEDIATE` transactions for IPAM, generation bumps, TOTP anti-replay,
  and one-time setup tokens.
- **Monthly Traffic Accounting:** monotonic counter deltas update both all-time
  peer totals and `peer_traffic_monthly` (`YYYY-MM` UTC) atomically without
  cron reset jobs.
- **Secrets at Rest:** TOTP secrets and Telegram bot tokens are encrypted with
  `AES-256-GCM` using a host-local master key (`0600`).

## Three-Tier Dataplane

`internal/dataplane` automatically selects the best available VPN runtime:

1. **Host Kernel (`kernel`):** native Linux `amneziawg` DKMS module + `nftables`.
2. **Host Userspace (`userspace`):** static `amneziawg-go` 3.1+ daemon (OpenVZ/LXC/custom kernels).
3. **Docker Adapter (`docker` / `Nezia Lite`):** zero-downtime adoption of existing
   `amnezia-awg` / `awg3` / `amnezia-xray` containers with `Safe-Merge` and
   `D-47 docker-safe` firewall rules.

## Amnis Router & Transit Integration

- `device_type=router` peers emit `MTU=1340`, `Keepalive=25`, `cascade` URI
  rewriting, and optional `AMNIS_S2S` `RoutedCIDRs` in `AllowedIPs`.
- `/sub/<token>` serves `schema_version: "2.0"` JSON with `ETag` / `304 Not Modified`,
  ordered `failover_endpoints`, and ready-to-paste `amnis` CLI commands.
- **Declarative Mode B Smart Entry & Multi-Exit Failover ([ADR-0012](../adr/0012-declarative-smart-entry-and-multi-exit.md)):**
  - Pure-Go **Amnis ULM 2.0** (`internal/core/ulm`: 17 curated & community lists, 8 input formats, zero-allocation reversed-label `RadixEngine`).
  - Embedded **Native Go DNS Engine** (`:5353`, transparent `nft redirect` from `client_ifaces :53` without conflicting with `systemd-resolved`), split-upstream DoH/DoT (`SO_MARK=0x10` for VPN domains, direct WAN for RU/bypass), LRU/TTL + RFC 8767 serve-stale cache, and synchronous `@vpn_dst` injection into non-destructive `table inet brain`.
  - **Zero-Trust Multi-Exit Backbone (`table 100`):** 1-click `LinkExitNode` generates Entry Curve25519 keys strictly on-host (zero private keys in SQLite), auto-admits Entry IP into Exit Stealth Source-IP ACLs (`PortACLs`), and enforces a `blackhole default metric 100` kill-switch with a hysteresis `SO_BINDTODEVICE` watchdog.

## Architecture Invariants (AST-Enforced)

`internal/meta/architecture_test.go` enforces at `go test` time:

- `internal/core/*` never imports `internal/platform/*`, `internal/dataplane/*`, `net/http`, or `database/sql`.
- Every non-test `.go` file is ≤ 250 lines and starts with `// SPDX-License-Identifier: AGPL-3.0-only`.
- Structured logging uses `log/slog` `NewTextHandler` (`logfmt`) exclusively.
- Every `//nolint:<linter>` directive includes an inline justification.
