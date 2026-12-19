# Changelog

All notable public releases of **Nezia 2.0** are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/).

## [Unreleased] — Nezia 2.0

### Added

- **Unified Go 1.27 Control Plane (`nezia`) & Edge Agent (`nezia-agent`):** static `CGO_ENABLED=0` binaries under `AGPL-3.0-only`, running at ~19–25 MiB RAM with zero PostgreSQL, Caddy, or Docker dependencies on standard Linux installs.
- **Privilege Separation:** unprivileged `nezia.service` (`nezia serve`) communicates with `nezia-agent.service` over a local Unix socket or TLS 1.3 mTLS (`/agent/v1`). Server VPN private keys never enter SQLite.
- **Embedded Pure-Go SQLite (WAL):** split read/write connection pools (`MaxOpenConns(1)` writer + `BEGIN IMMEDIATE`), `AES-256-GCM` secrets encryption at rest, hot online `VACUUM INTO` backups, and zero-cron calendar-month traffic accounting (`peer_traffic_monthly`).
- **Three-Tier Dataplane & `Nezia Lite`:** automatic selection across `kernel` (native Linux `amneziawg` DKMS), `userspace` (`amneziawg-go` 3.1+), and `docker` (`Nezia Lite --lite` zero-downtime adoption with `Safe-Merge`, `D-47 docker-safe`, and `nezia uninstall --keep-vpn`).
- **Embedded Svelte 5 Progressive PWA (`Obsidian & Gold`):** desktop & mobile-first Web Admin Panel with Dark/Light/Auto themes, RU/EN localization, SSE live updates, 2-step SSH probe-first node enrolment, native 2-part AmneziaVPN Multi-QR, and calendar-month user/peer traffic.
- **Built-in Go Telegram Bot:** in-process `github.com/go-telegram/bot` with live Settings reload, token redaction, Web OTP (`/weblogin`), user requests, support tickets, and real-time fleet alerts.
- **`Amnis` Router Integration:** `device_type=router` peers (`MTU=1340`, `Keepalive=25`), `/sub/<token>` JSON v2 with `ETag`/`304`, ordered `failover_endpoints`, `AMNIS_S2S` routed LAN CIDRs, `AmnisRouterPanel` UI, and SHA-256-verified `Amnis ULM 2.0` OTA feed sync for Smart Entry nodes.
- **Zero-Dependency v1 Migration (`nezia migrate-pg`):** lossless migration from Nezia 1.x PostgreSQL 17 databases (preserving Argon2id hashes, TOTP secrets, tokens, peers, relays, and traffic).
