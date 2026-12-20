---
title: Web Admin Panel Design
description: Single-node-first Svelte 5 Progressive PWA design, Obsidian & Gold visual system, and Day-2 ergonomics in Nezia 2.0.
---

# Web Admin Panel Design

Nezia 2.0 embeds its Web Admin Panel directly inside the single `nezia` Go binary (`//go:embed` of a Vite 8 + Svelte 5 bundle, ~102 KB gzipped JS + ~6.6 KB gzipped CSS). No external Nginx, Node.js, or frontend container is needed.

---

## 1. Core UX Principles

1. **Single-Node-First, Fleet-Ready:** A single VDS operator immediately sees their peers, monthly traffic, and host security health without multi-node clutter. Fleet controls (Nodes, L4 Relays, Smart Entry) scale smoothly when additional nodes are enrolled.
2. **Obsidian & Gold Aesthetic + Accessible Light Mode:** High-contrast dark-first design (`#09090b` canvas, `#f5b400` gold accent, WCAG AA+ contrast) with automatic system theme detection and a crisp Light mode toggle.
3. **Bilingual Native (`EN` / `RU`):** Full instant client-side localization covering every dashboard label, security check, modal, and onboarding wizard.
4. **Mobile-First Progressive PWA:** Installable App Shell with iOS/Android safe-area insets and bottom tab navigation. The Service Worker caches static UI assets only; `/api/*` and `/sub/*` remain strictly `NetworkOnly`.
5. **Security Visibility Without Alarmism:** Legacy AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`) is flagged **critical** (high risk of IP/VDS DPI blocking) with a guided zero-downtime parallel upgrade wizard into **AWG 3.1+ Mode A**.

---

## 2. Information Architecture (5 Primary Views)

1. **Overview (`/`):**
   - Interactive **Multi-Node Host Strip** (live CPU load, online peer count, and per-host monthly traffic; clicking a host scopes the entire dashboard to that node).
   - Host-scoped KPI cards showing active clients, online count, and **calendar-month client traffic** (resetting cleanly on the 1st of each month, automatically excluding `infra`/backbone peers from double-counting), plus a **Top-5 monthly consumers** widget.
   - Peer table with instant search, status/node/role filters (including a dedicated **`Infra (N)`** filter pill), 1-click **New Config** (`Client` or `Amnis Router`, AWG 3.1+ or Xray Reality), editable peer role in Peer Drawer (`Client / Amnis Router / Infrastructure`), Multi-QR modal, peer delegation/transfer, and curated **VPN Client Apps** launcher (`#1 DefaultVPN` → `#2 AmneziaVPN` → `#3 AmneziaWG` `.conf`-only notice → `#4 Amnis Router`).
2. **Nodes & Relays (`/nodes`):**
   - Live CPU/RAM/Disk telemetry, discovered kernel/userspace/Docker VPN interfaces, public AWG parameters, D-47/AWG Security Audit checklist with 1-click **Harden Server**, 2-step TOFU SSH **Add Node** wizard, **Legacy AWG → 3.1+ Upgrade Modal**, and L4 Relay / Smart Entry ULM 2.0 script generators.
3. **Inbox (`/inbox`):**
   - Access requests and support tickets synced seamlessly with the optional in-process Telegram Bot.
4. **Users (`/users`):**
   - Canonical user directory (`installation_uuid`), calendar-month traffic aggregation per user, peer ownership assignment, and API key rotation.
5. **Settings (`/settings`):**
   - Organized 2-column desktop layout grouped by concern: **General** (appearance, language, and **Domain & Auto-HTTPS** Let's Encrypt wizard with free `deSEC`/`DuckDNS` guide, live DNS check, and *Public `/sub/*` only* Zero-Exposure toggle), **Security & Auth** (password, sessions, TOTP 2FA), **Telegram Bot** (live toggle, `AES-256-GCM` token, admin IDs, `@your_nezia_bot` live status), **Updates & Protocol** (Control Plane & agent release tracker + `ExtraParams` bulk config migration), and **Maintenance** (full Control Plane Backup & Restore with optional Argon2id + AES-256-GCM encryption, manifest/integrity verification, automatic `pre-restore` snapshot, local server backups table, and audit log).

---

## 3. Real-Time & Auth Mechanics

- **Live Telemetry via SSE (`/api/v1/events`):** Peer handshakes, online badges, and agent reconciliation status update live without manual refreshes.
- **Session Security:** `HttpOnly; SameSite=Strict` cookies + double-submit `X-CSRF-Token`, optional TOTP 2FA, and passwordless `/weblogin` Telegram Bot OTP.
- **Revocable Client Delivery (`/sub/<token>`):** Standalone zero-login page for end users with route switching (Direct / L4 Relay / Smart Entry), `.conf` download, `vpn://` copy, Multi-QR, and copy-paste **Amnis** router CLI commands.
