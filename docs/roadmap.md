---
status: active
version: 1.0
type: strategy
context: product-roadmap
tags: [roadmap, phases, planning, open-core]
last_audit: 2026-12-10
---

# Nezia Roadmap

> Product phases and their status. For Nezia 2.0 architecture, see
> [ADR-0011](adr/0011-nezia-v2-unified-go-svelte-sqlite.md) and
> [CHANGELOG.md](https://github.com/NeziaProject/nezia/blob/main/CHANGELOG.md).

Legend: ✅ Done · 🔄 In progress · ⬜ Planned · ❄️ Frozen

> **Realignment (2026-07-18, [ADR-0003](adr/0003-roadmap-realignment.md)
> accepted; updated 2026-11-25 by [ADR-0008](adr/0008-web-admin-panel-and-auth.md)).**
> The product roadmap below is **superseded in sequence** by the N0–N4
> evolution path. **Stages 6.3–6.4 (gamification, economy, monetization) remain
> frozen behind N4** ([ADR-0002](adr/0002-core-license-and-plugin-boundary.md),
> AGPL + out-of-process private plugin). **Stage 6.5 (Open-Core Admin Web
> Panel)** is **unfrozen** by ADR-0008 as a single-node-first lightweight SPA
> without billing/economy coupling. Active platform: [ADR-0011](adr/0011-nezia-v2-unified-go-svelte-sqlite.md).

## Stage 5 — Stabilization & Open-Source Ready ✅

- ✅ **5.7 Robust Infrastructure** — sync engine and notifications.
- ✅ **5.8 Robust Core & Config** — Pydantic Settings, typing, removal of raw `os.getenv`.

## Stage 6 — Nezia Enterprise 🔄

### 6.1 Foundation (Stability) ✅

- ✅ Alembic migrations, service layer, FastAPI lifespan.
- ✅ **6.1.5 Async Engine** — fully async (asyncpg + aiodocker).

### 6.2 Fortress & Dialogue (Brain & Support) 🔄

- ✅ **Infrastructure Stability** — CPU-safe loop, Docker singleton, protocol isolation.
- ✅ **Xray Intelligence** — auto-patching `server.json`, persistent traffic accumulation.
- ✅ **Admin & Support 2.0** — unified UI for requests and tickets, separated
  management hubs, admin dashboard.
- ✅ **Auto-Pilot Mode** — balance-based automated configuration creation
  (toggleable), custom price management.
- ✅ **Analytics & Intelligence** — traffic snapshots, smart filters, consumption
  dynamics, top-users dashboard.
- ⬜ **Refactoring (Crystal)** — global code review, SQL optimization, error
  unification, shrink mypy baselines.

### 6.2.5 Infrastructure Evolution ✅

- ✅ **Golden Image** — stable CI image (`nezia-ci:latest`).
- ✅ **Resilient Testing** — fully async tests with isolated sessions.
- ✅ **Smart Independence** — per-component versioning (`api-v*` / `bot-v*` /
  `core-v*` via python-semantic-release) and path-gated builds. Delivered by the
  fleet-alignment initiative.

## N-path — historical v1 evolution sequence (ADR-0003)

> End-to-end user VDS onboarding spec:
> [explanation/vds-onboarding-pipeline.md](explanation/vds-onboarding-pipeline.md).

- ✅ **N0** — verified baseline, secure-by-default, migrate-then-start, honest
  Postgres tests (sessions 8–13).
- 🔄 **N1** — de-single-host: ✅ N1.1 `Node` model · ✅ A6/A7 prep · ✅ N1.2
  MP side of [ADR-0005](adr/0005-node-agent-contract.md): `/agent/v1`
  endpoints + node auth + desired-state generator + report ingestion + async
  provisioning (CP1-5) · 🔄 N1.3 de-Telegram identity: ✅ CP-A/CP-B (`user_uuid` dual-write across all child tables + `POST /users/{id}/api-key` + `GET /users/uuid/{uuid}` + `X-Api-Key` `/me` & `/me/configs`); ⬜ CP-C/D PK cutover.
- ✅ **N2** — Go agent (`nezia-agent`, public, Apache-2.0): ✅ CP1–4
  (tooling/CI/transport/reconcile skeleton, v0.2.0 accepted) · ✅ CP5 dockerctl +
  real awg/xray reconcile (live-verified E2E, v0.6.0) · ✅ **CP6** release + real
  test node: CP6.1 systemd deb/rpm service (v0.7.1, live) · CP6.2a persistent
  MP-exposure fence · CP6.3 AWG ADD-path verify · CP6.4 security hardening
  (SECURITY.md + fuzzing; CP6.2b TLS → Phase 5 Nebula; see
  [strategy → security-hardening.md](security-hardening.md)).
- 🔄 **Onboarding block** ([ADR-0006](adr/0006-onboarding-and-administration-model.md),
  [ADR-0009](adr/0009-vds-onboarding-and-day1-access.md),
  [vds-onboarding-pipeline.md](explanation/vds-onboarding-pipeline.md)):
  - ✅ **Milestone 1 (Core Self-Hosted MVP):** `nezia-agent bootstrap` (`v0.8.1`), `install.sh`, Docker Compose all-in-one (`postgres:17`, `nezia-api`, `nezia-web`, `nezia-awg:3.1` strictly AWG 3.1 Mode A), `--adopt`, incremental D-47 hardening, `nezia-admin.conf` + one-time `/setup?token=...`, VPN-first `https://<vpn-gw>` + opt-in `--domain` + emergency `ssh -L` (E2E-verified on `eu-test-1`), and ✅ MP-side one-shot TOFU SSH `+ Add Node` (`POST /nodes/bootstrap/{probe,run}` + Web Panel SSH tab).
  - ✅ **Milestone 2 (Zero-Friction UX):** ✅ one-shot local `nezia-helper` desktop utility (`v0.1.1` GA, zero VPN drivers, TOFU SSH + loopback `/setup` tunnel, Windows/macOS/Linux binaries). ✅ `/sub/<token>` revocable client delivery page & standalone Web user/peer creation (`AmneziaWG 3.1 Mode A` `.conf` + `vpn://` copy + iOS `--` warning). ✅ static Zero-SSH `cloud-init` YAML generator (standalone + pull-only fleet node) & Telegram Bot OTP (`/weblogin <code>`).
  - ⬜ **Milestone 3 (Zero-Friction TLS & Tier 0):** DNS-01 `*.nodes.nezia.dev` valid Let's Encrypt certs for private VPN IPs + Hosted Tier-0 SaaS. *Explicit v1.x non-goal: proprietary VPN client app.*
- ✅ **Day-2 Transit block** ([ADR-0010](adr/0010-day2-relay-and-smart-entry.md)):
  - ✅ **Phase R1 (L4 Relay MVP):** `NodeRole.relay`, `relay_forwards` N:M CRUD API (`/relays/*`, Alembic `c5d6e7f8a9b0`), hardened `nftables` + `systemd` 1-liner (`--uninstall`, `forward` drop fix), `universal` + `amnezia-client 5.1.1.10` `cascade_endpoint`/`cascade_port` URI transform (compatible with `DefaultVPN`), `/sub/<token>` route switcher, and `ServerPage` progressive-disclosure Relay wizard + `PeerDrawer` route selector.
  - ✅ **Phase R2 (Managed L4 Relay):** `DesiredState.relays[]` + `Report.relay_stats[]` (`relay-v1`) in `nezia-agent` (`v0.9.0`, `internal/relay/`, atomic `nftables` + `forward policy drop` hooks + `nft -j` stats), MP desired-state & monotonic anti-IDOR telemetry (`d6e7f8a9b0c1`), on-demand PKI + `nftables` SSH relay bootstrap, and Web Panel Managed Relay selector, live stats & `TopologyMap` relay chains.
  - ✅ **Phase R3 (Day-2 Smart Entry Wizard):** Reproducible Mode B `entry` + `exit` companion bootstrap scripts (`AWG 3.1 Mode A` + optional `SmartDNS` / `inet nezia_brain` RU split + `awg-backbone` + Exit Caddy ACL sync), Hybrid default routing (`entry` → `standalone` → `exit`, never `relay`), Grace-Period Migration + handshake-gated Exit cleanup (`/relays/smart-entry/*`), and Mode B wizard UI in `AddRelayModal`.
- ⬜ **MP-N1** — relocate the MP off the VDS (it becomes a Wormhole R&D node).
- ⬜ **N3** — AGW gateway + de-Telegram identity surface · ⬜ **N4** — plugin
  boundary (unfreezes 6.3–6.5).

## Stage 6.3 — Growth & Gamification ❄️ (frozen behind N4)

- Adaptive UI (capabilities check).
- Core economy (balance / transactions) + welcome bonus.
- Referral System 2.0 (dashboard + reward on purchase).
- Smart Onboarding 2.0 (auto-trial creation).

## Stage 6.4 — Monetization & Security ❄️ (frozen behind N4)

- Anti-abuse system (IP monitoring).
- Plugin architecture (modular paid extensions).
- Telegram Stars integration.

## Stage 6.5 — Expansion (Open-Core Admin Web Panel) ✅ (delivered by [ADR-0008](adr/0008-web-admin-panel-and-auth.md))

- ✅ Single-node-first Admin Web Panel (`web/`, React 19 + Vite + Tailwind v4 SPA, Obsidian & Gold, `web-v0.14.0`) with progressive multi-node disclosure, RU/EN i18n, Mobile-First iOS layout (bottom Tab Bar + card views), native 2-part AmneziaVPN Multi-QR, 30-day live Total Traffic, per-node host/interface telemetry (`nezia-agent v0.10.0`), edge-triggered fleet/inter-node event logs, Inbox, Users, and 5-tab Settings.
- ✅ Browser auth contour (`Argon2id` + TOTP with anti-replay + Bot OTP with explicit anti-CSRF confirmation, `HttpOnly` cookies + CSRF, `api-v0.27.0`, `bot-v0.11.0`, `core-v0.8.0`) and Zero-Exposure hardened Caddy deployment (`https://10.200.1.1`, HSTS + `X-Real-IP` + restricted `10.200.1.2/32` `/agent/v1/*` proxy).
- Spec: [explanation/web-panel-design.md](explanation/web-panel-design.md).
- ✅ **Pre-OSS Launch Sprint 1:** Telegram Bot OSS identity alignment (removed personal prod copy & internal jargon, gated economy UI behind `economy_enabled`, aligned RU/EN `messages.ftl`, surfaced `/sub/<token>` + fleet offline/link alerts) + public `README.md` / `LICENSE` (AGPL-3.0 + Apache-2.0) showcase sync with 4 anonymized screenshots + full security/performance/test hardening (Blocks A–D, T1–T4).

## Nezia 2.0 — Unified Go + SQLite + Svelte 5 Platform ✅ ([ADR-0011](adr/0011-nezia-v2-unified-go-svelte-sqlite.md))

> Frozen v1 Python/React/Postgres stack is preserved on `v1-legacy` (`v1-legacy-final`).

- [x] **Phase 0:** `v1-legacy` freeze, ADR-0011, Go `1.27.5` monorepo (`AGPL-3.0-only`), AST guards (`internal/meta`), GitHub Actions CI & GoReleaser v2 (`9aae0fa`).
- [x] **Phase 1:** Pure domain models (`UUID`-first users / N1.3, `Node.OwnerID`, `NodeInterface`, `DeviceType=router` + `RoutedCIDRs`), `Argon2id`/`AES-256-GCM`/`TOTP`, `AWG 3.1+ Mode A` + `universal`/`cascade` URI + Xray model, pure-Go SQLite WAL split pools + `VACUUM INTO` (`19a839e`).
- [x] **Phase 2:** 3-tier dataplane (`kernel` → `userspace` → `docker` `Nezia Lite` with `Safe-Merge` & `D-47 docker-safe`), `/agent/v1` Unix/mTLS client, L4 `nftables` relay + `nft -j` stats, D-47/D-50 audit + telemetry, `cmd/nezia-agent` & `nezia agent`/`doctor` (`c8d9bf8`).
- [x] **Phase 3:** Built-in ECDSA PKI, HTTP/TLS/ACME/mTLS/Unix server, REST API, SSE Hub, `/sub/<token>` SSR HTML + `Amnis` JSON v2, `/agent/v1` control-plane endpoints, `nezia serve`/`setup-token` (`ef47cc6`).
- [x] **Phase 4:** Built-in Go Telegram Bot (`github.com/go-telegram/bot v1.32.0`, live Settings toggle, `RedactToken`, RU/EN, Web OTP `/weblogin`, fleet alerts, mock Bot API tests, `bce234a`).
- [x] **Phase 5:** Full-featured Svelte 5 + Scoped CSS + Progressive PWA (`Obsidian & Gold × Amnis`, Multi-QR, `Amnis Router` tab, Zero-Exposure `/sub` guard, Vitest + `svelte-check`, `790136f`).
- [x] **Phase 6:** CLI (`bootstrap --lite`, `uninstall --keep-vpn`, `status`, `update` SHA-256 OTA, `enrol-ssh` TOFU), privilege-separated systemd units, GitHub OSS `install.sh`, and Debian 13 cold-start E2E on `eu-exit-2` (`01b9ddf`, `af84b59`).
- [x] **Phase 7:** Zero-deps `nezia migrate-pg` (v1 PG17 → v2 SQLite), `/agent/v1` wire parity, zero-downtime live production cutover on `eu-exit-1` across all 3 fleet nodes (`eu-exit-1`, `entry-1`, `eu-relay-1` at 23.8 MB RAM), plus Obsidian & Gold WebUI overhaul & 2-step SSH probe-first enrolment (`ed2b473`..`601802b`).
- [x] **Phase 8:** `Amnis` router integration (`amnis vpn add <sub-url>`, JSON v2 + `ETag`/`304`, relay failover sync, `AMNIS_S2S`, `ULM 2.0` SHA-256 OTA feed, `AmnisRouterPanel` UI, `90cb30c`).
- [x] **Phase 9:** Merge `v2` → `main` & Public GitHub OSS launch (`github.com/NeziaProject/nezia`, `nezia-lab` SOPS companion, Cosign/SBOM, clean outsider VDS test — shipped `v1.0.0`–`v1.2.0` GA).
