---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, web, admin-panel, auth, ui, spa, security, single-node]
last_audit: 2026-11-25
---

# 0008 — Single-node-first Web Admin Panel, lightweight SPA stack & browser auth

**Status:** Accepted (2026-11-25). Builds on [ADR-0001](0001-api-service-token.md)
(service-token contour), [ADR-0002](0002-core-license-and-plugin-boundary.md)
(AGPL-3.0 open core), [ADR-0004](0004-repository-topology.md) (monorepo core),
[ADR-0005](0005-node-agent-contract.md) (pull-only agent), and
[ADR-0006](0006-onboarding-and-administration-model.md) (standalone single-VDS
first, channel-independent identity). **Partially supersedes**
[ADR-0003](0003-roadmap-realignment.md) by unfreezing the Open-Core Admin Web
Panel ahead of N3/N4 while keeping economy/gamification (6.3–6.4) frozen.

## Context

Nezia's Management Plane (`nezia_api`) and pull-only Go agent (`nezia-agent`)
are now live in production, covering node audits (`D-47`/`D-50`), peer traffic
accounting, declarative provisioning, and request/ticket workflows. Managing
these workflows exclusively through Telegram inline keyboards hits UX limits
for tables, QR/config inspection, server audits, settings management, and
traffic visualization.

ADR-0003 originally froze Stage 6.5 (Web Panel) behind N4 (out-of-process
economy plugin). In practice, an **Open-Core Admin Web Panel** has no
dependency on billing plugins or AGW (N3): it consumes existing admin REST
endpoints plus a browser-safe authentication contour.

At the same time, per ADR-0006, the primary self-hosted audience runs **one
standalone VDS** — multi-node fleets (e.g., 2-node entry/exit setups) are a
special case, not the baseline UX. And at solo-maintainer scale, a heavy
enterprise frontend stack (SSR runtime, FSD folder explosion, dozens of UI
dependencies) would introduce unnecessary operational and maintenance drag.

## Decision

### 1. Single-Node First, Multi-Node Progressive Disclosure

- The default UI (`nodes.length <= 1`) centers on a single **My Server**
  card (health, protocol status, D-47/D-50 audit, 1-click harden) and the
  **Clients & Configs** management table — no redundant `Node` column or
  multi-node topology clutter.
- When `nodes.length >= 2`, the UI automatically expands to show the
  interactive SVG topology / split-tunnel map, node column, and node filter.
- Full screen/settings specification lives in
  [../explanation/web-panel-design.md](../explanation/web-panel-design.md).

### 2. Lightweight Static SPA in Root `web/`

- **Location:** root `web/` directory inside this monorepo (not `services/web`),
  preventing collisions with the Python `uv` workspace glob `services/*` and
  keeping `node_modules` out of Python systemd tar-deploys.
- **Stack (intentionally lean, ~6 runtime deps):**
  - `React 19` + `TypeScript` (`strict: true`) + `Vite` + `Tailwind CSS v4`
  - `@tanstack/react-query` (caching, 15s telemetry polling, mutations)
  - `wouter` (minimal SPA routing) · `lucide-react` (icons) · `qrcode.react` (SVG QR)
  - Tooling: `pnpm`, `Biome` (lint + format), `Vitest` (unit tests).
  - **Explicitly excluded from MVP:** SSR/Node production runtime, FSD folder
    hierarchy, TanStack Router/Table, Recharts/ECharts (use pure SVG charts and
    topology), `i18next` runtime bloat, MSW/Playwright until post-MVP.
- **Versioning & CI:** independent PSR tag `web-v*` with path-gated CI jobs
  under `web/**`. Production serves pre-built static `web/dist/` (**0 MB
  Node.js RAM** on the VDS).

### 3. Visual System (`BI-014` — Variant A: Obsidian & Gold Telemetry)

- Shares Nezia's registered brand identity (`BI-014`, `#F5B400` Gold `SHIELD`).
- Dark-first palette (`#09090B` canvas, `#111114` cards, `1px #27272A` borders,
  `#F5B400` primary accent) with a full Light theme toggle (`#F4F4F5` / `#FFFFFF`
  / `#CA8A04` WCAG-AA accent), monospaced `tabular-nums` for IPs/traffic/keys,
  and right-hand slide-over drawers for peer QR/config delivery and node audits.

### 4. Browser Authentication Contour (No Service Token in Browser)

- The browser **never** receives `API_SERVICE_TOKEN` (`X-Service-Token` stays
  strictly Bot/M2M internal per ADR-0001).
- Introduce `require_admin_or_service` in `nezia_api.security`:
  - Accepts `X-Service-Token` (existing callers, backward-compatible) OR a
    valid `HttpOnly; Secure; SameSite=Strict` session cookie (`nezia_session`)
    paired with double-submit `X-CSRF-Token` on state-changing requests.
  - Refresh tokens are stored hashed in PostgreSQL (`web_sessions`) with
    rotation and per-session revocation.
- **Dual Login UX (channel-independent per ADR-0006):**
  1. **Admin password (`Argon2id`) + optional TOTP 2FA** (`admin_accounts`
     table, zero Telegram dependency for self-hosters).
  2. **One-time Bot OTP** confirmed via `@your_nezia_bot` (`is_admin` gated,
     showing client IP & User-Agent).
- `/auth/*` endpoints enforce strict IP rate-limiting and write real actor IDs
  to `audit_logs`.

### 5. Zero-Exposure Deployment by Default

- Production deployment places **Caddy** in front of `web/dist/` and proxies
  `/api/*` same-origin to `127.0.0.1:8000` (eliminating cross-origin cookies).
- **Default posture (Zero-Exposure):** Caddy binds only to the private VPN
  overlay (`10.200.1.1`) / localhost — zero public web ports exposed to the
  internet. Public HTTPS domain (`panel.<domain>` via Let's Encrypt) remains an
  opt-in self-hoster configuration.
- Open-Core boundary preserved: billing/balance widgets stay hidden behind a
  capability flag until the private economy plugin (ADR-0002 / N4) exists.

## Consequences

- **+** Operators gain a fast, zero-runtime-overhead web UI tailored to
  single-node self-hosters while scaling seamlessly to multi-node fleets.
- **+** Clean separation of browser auth from internal service tokens; full
  session revocation and audit attribution.
- **+** Keeping `web/` in the monorepo preserves atomic API+UI commits without
  breaking the Python `uv` workspace.
- **−** Adds a lightweight Node/pnpm build step to CI (`quality-web` / `web-v*`,
  path-gated so Python-only commits pay zero cost).
- **−** Economy/monetization screens remain out of scope until N4; user
  self-service web portal remains gated on N1.3 CP-B (`user_uuid` cutover).

## Links

- [Web Panel UX, Settings & API Design](../explanation/web-panel-design.md)
- [ADR-0001 service token](0001-api-service-token.md) ·
  [ADR-0003 roadmap realignment](0003-roadmap-realignment.md) ·
  [ADR-0006 onboarding & administration](0006-onboarding-and-administration-model.md)
