---
title: HTTP API Reference
description: Control Plane Admin REST API (/api/v1), Pull-Only Agent API (/agent/v1), and Client Subscription Delivery (/sub) in Nezia 2.0.
---

# HTTP API Reference

Nezia 2.0 exposes three strictly separated HTTP surfaces served by `nezia serve`:

1. **Admin Control API (`/api/v1/*`)** — JSON REST + Server-Sent Events (SSE) powering the embedded Svelte 5 PWA and optional automation.
2. **Pull-Only Agent API (`/agent/v1/*`)** — desired-state polling over Unix socket (local agent) or TLS 1.3 mTLS (remote fleet nodes).
3. **Public Client Delivery (`/sub/{token}`)** — revocable per-peer config delivery (HTML page, `.conf`, `vpn://`, and **Amnis** JSON v2 with `ETag`).

---

## 1. Authentication & CSRF Model

- **Browser Sessions:** `HttpOnly; SameSite=Strict` signed session cookie (`nezia_session`, `Secure` enabled on HTTPS) stored in SQLite (`web_sessions`), paired with double-submit `X-CSRF-Token` validation on all mutating methods (`POST`, `PATCH`, `PUT`, `DELETE`).
- **TOTP 2FA & Bot OTP:** Optional RFC 6238 TOTP (`AES-256-GCM` secret at rest) and passwordless one-time login codes confirmed via `@your_nezia_bot` (`/weblogin`).
- **M2M Plugins:** Optional `X-Service-Token` constant-time authentication for out-of-process extensions ([ADR-0002](../adr/0002-core-license-and-plugin-boundary.md)).
- **Errors:** Consistent JSON error payloads `{"error": "<message>"}` with standard HTTP status codes (`400`, `401`, `403`, `404`, `409`, `429`, `500`).

---

## 2. Health, Day-1 Setup & Auth (`/api/v1`)

| Method & Path | Auth | Purpose |
| :--- | :---: | :--- |
| `GET /health`, `GET /api/v1/health` | Public | Liveness probe returning `status`, `version`, and `mode`. |
| `GET /api/v1/setup/status` | Public | Reports whether initial admin onboarding is complete. |
| `POST /api/v1/setup/complete` | One-time token | Creates the initial admin account and invalidates the setup token. |
| `POST /api/v1/auth/login` | Public | Password (+ optional TOTP) sign-in. |
| `POST /api/v1/auth/bot-otp/start` | Public | Starts a Telegram Bot `/weblogin` OTP challenge. |
| `GET /api/v1/auth/bot-otp/{id}` | Public | Polls OTP approval status. |
| `POST /api/v1/auth/bot-otp/exchange` | Public | Exchanges an approved OTP challenge for a browser session. |
| `GET /api/v1/auth/me`, `PATCH /api/v1/auth/me` | Admin | Inspects current admin profile or changes password/display settings. |
| `GET /api/v1/auth/sessions`, `DELETE /api/v1/auth/sessions/{id}` | Admin | Lists and revokes active browser sessions. |
| `POST /api/v1/auth/totp/{enroll,enable,disable}` | Admin | Manages RFC 6238 2FA enrollment. |
| `POST /api/v1/auth/logout` | Admin | Invalidates the current session cookie. |

---

## 3. Peers, Client Apps & Delegation (`/api/v1/peers`)

| Method & Path | Purpose |
| :--- | :--- |
| `GET /api/v1/client-apps` | Curated VPN client catalog (`#1 DefaultVPN` iOS App Store, `#2 AmneziaVPN` Play & official GCS mirror, `#3 AmneziaWG` `.conf`-only, `#4 Amnis Router`) — zero GitHub links. |
| `GET /api/v1/peers` | Lists peers with live online status, handshake age, calendar-month RX/TX, protocol freshness (`stale`), and route metadata. |
| `POST /api/v1/peers` | Provisions an AmneziaWG 3.1+ Mode A peer (`device_type`: `standard`, `router`, or `infra`) or Xray VLESS Reality peer; optional `notify_telegram` delivers to linked users. |
| `GET /api/v1/peers/{id}` | Returns full peer details, `.conf`, `vpn://` URI, Multi-QR payloads, and Amnis router commands. |
| `PATCH /api/v1/peers/{id}` | Updates label, `device_type` (`standard` / `router` / `infra`), pause/resume state, `expires_at` / `extend_days`, or router `AMNIS_S2S` CIDRs. |
| `POST /api/v1/peers/{id}/reissue` | Rotates client keypair / re-renders config against current node protocol parameters. |
| `POST /api/v1/peers/{id}/transfer` | Delegates peer ownership to another user (optionally notifying them via Telegram Bot and revoking prior `/sub` token). |
| `DELETE /api/v1/peers/{id}` | Permanently revokes a peer and increments node desired-state generation. |
| `GET /api/v1/peers/{id}/conf` | Downloads raw `.conf` file. |
| `GET / POST / DELETE /api/v1/peers/{id}/share` | Inspects, issues, rotates, or revokes the peer's `/sub/{token}` share link. |

---

## 4. Fleet Nodes, Protocol Evolution & Relays (`/api/v1/nodes`, `/api/v1/relays`)

| Method & Path | Purpose |
| :--- | :--- |
| `GET /api/v1/nodes`, `GET /api/v1/nodes/{id}` | Lists fleet nodes with live telemetry, discovered interfaces, `is_control_plane`, `peer_count`, and D-47/AWG security audit score. |
| `DELETE /api/v1/nodes/{id}` | Deletes a secondary fleet node (returns `409 Conflict` for the active primary Control Plane node). |
| `POST /api/v1/nodes/enrol` | Registers a pull-only fleet node and issues/rotates its mTLS agent token. |
| `POST /api/v1/nodes/ssh/probe` | Read-only TOFU SSH probe capturing host fingerprint, OS/kernel/RAM, and existing VPN containers. |
| `POST /api/v1/nodes/ssh/bootstrap` | One-shot pinned SSH installation of `nezia-agent` (credentials wiped from RAM immediately after dial). |
| `PATCH /api/v1/nodes/{id}` | Updates node name (unique), public endpoint, poll interval, `active`/`draining` status, or `safe_merge`. |
| `PATCH /api/v1/nodes/{id}/protocol` | Updates node AmneziaWG parameters (including forward-compatible `ExtraParams`), flagging outdated peers as `stale`. |
| `POST /api/v1/nodes/{id}/migrate-configs` | Bulk-migrates `stale` peers (`rerender` or `reissue`) to the updated node protocol profile. |
| `POST /api/v1/nodes/{id}/awg31-upgrade-script` | Generates a self-contained AWG 3.1+ Mode A parallel interface setup script (with valid CPS `I1` packets & Docker `FORWARD` rules). |
| `POST /api/v1/nodes/{id}/migrate-legacy` | Clones peers from a legacy AWG `< 3.1` interface into the parallel AWG 3.1+ interface for zero-downtime cutover. |
| `POST /api/v1/nodes/{id}/harden` | Queues host hardening (`D-47` / `docker-safe`) on the node agent. |
| `POST /api/v1/nodes/{id}/harden-ssh` | Queues fail-closed Zero-SSH OpenSSH hardening (`sshd -t`, root key check, optional port + Fail2Ban/UFW sync). |
| `POST /api/v1/nodes/{id}/setup-awg` | Queues zero-SSH pull-only AmneziaWG 3.1+ Mode A interface deployment on a clean fleet node. |
| `POST /api/v1/nodes/{id}/upgrade-agent` | Queues 1-click SHA-256 verified pull-only OTA upgrade for `nezia-agent` (`>= v1.3.0`). |
| `PATCH /api/v1/nodes/{id}/interfaces/{name}` | Updates per-interface management mode (`managed` / `safe_merge` / `readonly`) and network role (`vpn` / `home` / `roam` / `infra`). |
| `GET / PUT /api/v1/nodes/{id}/mesh` | Configures declarative Roam / Home LAN mesh rules (`table inet nezia_mesh`: P2P, CIDR bridges, MSS clamping). |
| `POST /api/v1/nodes/{id}/reconcile` | Forces an immediate desired-state reconciliation generation bump. |
| `GET / POST / PATCH / DELETE /api/v1/relays` | Manages L4 `nftables` Relays and Smart Entry routes. |
| `POST /api/v1/relays/script` | Generates a standalone stateless L4 `nftables` Relay setup script. |
| `POST /api/v1/relays/smart-entry/script` | Generates a Smart Entry split-routing script with SHA-256 verified **Amnis ULM 2.0** lists. |

---

## 5. Users, Inbox, Settings, Updates & Real-Time Events

| Method & Path | Purpose |
| :--- | :--- |
| `GET / POST / PATCH / DELETE /api/v1/users`, `POST /api/v1/users/{id}/api-key` | Manages users (username, display name, Telegram ID, `max_configs`, admin role, language), calendar-month traffic totals, and personal API keys. |
| `GET / POST / DELETE /api/v1/invites`, `GET /api/v1/invites/{id}/redemptions`, `POST /api/v1/invites/{id}/revoke` | Manages shareable VPN onboarding invites (limits, TTL, per-node targeting, redemption logs, revocation) for Telegram deep-links and public `/invite/{code}`. |
| `GET / PATCH /api/v1/requests`, `GET / POST / PATCH /api/v1/tickets` | Access requests (approving via `PATCH /api/v1/requests/{id}` provisions a real peer and delivers via Telegram) and support ticket inbox. |
| `GET / PUT /api/v1/settings`, `GET /api/v1/bot/status` | Manages encrypted runtime settings and hot-reloads the in-process Telegram Bot. |
| `GET /api/v1/settings/domain`, `POST /api/v1/settings/domain/{check,apply}` | Inspects Let's Encrypt certificate & `:443` readiness, validates DNS records, and enables/disables Auto-HTTPS (including `public_sub_only` Zero-Exposure mode) with graceful restart. |
| `GET /api/v1/system/updates`, `POST /api/v1/system/updates/check` | Tracks Control Plane & fleet agent versions against GitHub Releases. |
| `POST /api/v1/system/updates/upgrade-control-plane` | Queues 1-click SHA-256 verified Control Plane OTA via the local `cp-ota`-capable `nezia-agent`. |
| `GET /api/v1/maintenance/backups`, `GET / DELETE /api/v1/maintenance/backups/{name}` | Lists, downloads, or deletes local Control Plane backup bundles (`*.tar.gz` / `*.nezia-backup.enc`). |
| `POST /api/v1/maintenance/backup/export` | Exports a full Control Plane bundle (`VACUUM INTO` SQLite + `master.key` + `pki/*` + SHA-256 manifest, optional Argon2id + AES-256-GCM passphrase). |
| `POST /api/v1/maintenance/backup/verify` | Verifies an uploaded bundle (decrypts if encrypted, validates SHA-256 manifest + SQLite `PRAGMA integrity_check`) and returns manifest metadata. |
| `POST /api/v1/maintenance/backup/restore` | Fail-closed restore with automatic `pre-restore-*.tar.gz` safety snapshot and graceful post-restore restart. |
| `GET / PUT /api/v1/maintenance/s3` | Reads or updates S3-compatible off-site backup target settings (`AES-256-GCM` sealed credentials/passphrase, schedule, retention). |
| `POST /api/v1/maintenance/s3/test`, `POST /api/v1/maintenance/s3/upload` | Tests bucket connectivity via SigV4 `ListObjectsV2` or immediately uploads an encrypted bundle with retention pruning. |
| `POST /api/v1/maintenance/backup` | Legacy shortcut triggering a local unencrypted Control Plane backup snapshot. |
| `GET /api/v1/analytics/history`, `GET /api/v1/audit-logs` | Historical traffic series and immutable admin audit trail. |
| `GET /api/v1/events` | Server-Sent Events (SSE) stream for live peer status, telemetry, and node reconciliation updates. |

---

## 6. Pull-Only Agent API (`/agent/v1`) & Public Delivery (`/sub`)

- `POST /agent/v1/register` — registers node metadata, discovered VPN interfaces (`PruneNodeInterfaces`), and public AWG/Xray parameters.
- `GET /agent/v1/desired-state` — returns declarative peer list, generation counter, and pending hardening commands (supports `304 Not Modified` when generation is unchanged).
- `POST /agent/v1/report` — uploads live WireGuard/AWG peer handshakes, RX/TX counters, host metrics, and D-47/AWG security audit findings.
- `GET /sub/{token}` — renders the mobile-friendly self-service delivery page; append `?format=json` for **Amnis** JSON v2 (with `ETag` / `If-None-Match` `304` support, `failover_endpoints`, and `s2s_cidrs`).
- `GET /sub/{token}/conf` — direct `.conf` download (optional `?relay=<id>` route selector).
- `GET /invite/{code}`, `POST /invite/{code}` — public rate-limited `noindex` invite claim page (also allowed in `public_sub_only` mode); provisions a peer atomically and `303` redirects to `/sub/{token}`.
