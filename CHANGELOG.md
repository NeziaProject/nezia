# Changelog

All notable public releases of **Nezia** are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/).

## [1.0.0] - 2026-12-20

### Added

- **Unified Go 1.27 Control Plane (`nezia`) & Pull-Only Edge Agent (`nezia-agent`):** static `CGO_ENABLED=0` binaries under `AGPL-3.0-only` (~19–25 MiB RAM, zero PostgreSQL, Nginx, or Docker Compose required on clean hosts).
- **Privilege Separation:** unprivileged `nezia.service` (`User=nezia`, 0 `CAP_NET_ADMIN`) communicates with `nezia-agent.service` over a local Unix socket or TLS 1.3 mTLS (`/agent/v1`). Server VPN private keys never enter SQLite.
- **Embedded Pure-Go SQLite (WAL):** split read/write connection pools (`MaxOpenConns(1)` writer + `BEGIN IMMEDIATE`), `AES-256-GCM` encryption at rest for TOTP/bot secrets, hot online `VACUUM INTO` backups, and zero-cron calendar-month traffic accounting (`peer_traffic_monthly`).
- **Three-Tier Dataplane, `Nezia Lite` (`Safe-Merge`) & Xray Reality:** automatic selection across `kernel` (native Linux `amneziawg` DKMS), `userspace` (`amneziawg-go` 3.1+), and `docker` (`Nezia Lite --lite` zero-downtime adoption of `amnezia-awg`, `amnezia-awg2`, and `amnezia-xray` with `D-47 docker-safe`, VLESS Reality provisioning, and clean `nezia uninstall --keep-vpn`).
- **Zero-Downtime Legacy AWG `< 3.1` Upgrade Wizard:** flags AWG `1.0` / `1.5` / `2.0` as critical DPI/IP blocking risks and generates a self-contained parallel **AWG 3.1+ Mode A** migration script + peer cloner without disconnecting existing users.
- **Embedded Svelte 5 Progressive PWA (`Obsidian & Gold`):** desktop & mobile-first Web Admin Panel with Dark/Light/Auto themes, RU/EN i18n, live SSE telemetry, 2-step TOFU SSH node enrolment, peer delegation/transfer, curated VPN client catalog (`#1 DefaultVPN` → `#2 AmneziaVPN` → `#3 AmneziaWG` `.conf`-only notice → `#4 Amnis Router`), and 2-part AmneziaVPN Multi-QR.
- **Service Updates & Protocol Evolution:** version tracking for Control Plane & fleet agents, fail-closed SHA-256 `sudo nezia update` with self-check and automatic rollback, and forward-compatible per-node `ExtraParams` + bulk `migrate-configs`.
- **Optional Built-In Telegram Bot:** in-process `github.com/go-telegram/bot` with live Settings toggle, token redaction, `/weblogin` Web OTP, `/apps`, peer delivery notifications, requests, tickets, and fleet alerts.
- **Native `Amnis` Router & Transit Integration:** `device_type=router` peers (`MTU=1340`, `Keepalive=25`), `/sub/<token>?format=json` v2 with `ETag`/`304`, stateless `nftables` L4 Relays, Smart Entry scripts with SHA-256-verified **Amnis ULM 2.0** lists, `failover_endpoints`, and `AMNIS_S2S`.
- **Verifiable Supply Chain & Docs Site:** Keyless Sigstore Cosign `.bundle`, Syft SPDX SBOMs, GitHub SLSA Build Provenance attestations, VitePress EN/RU documentation site (`https://neziaproject.github.io/nezia/`), and AI-agent `llms.txt` + `SKILL.md`.
