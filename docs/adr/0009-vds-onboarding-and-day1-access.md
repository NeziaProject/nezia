---
status: active
version: 1.0
type: adr
context: vds-onboarding-and-day1-access
tags: [adr, onboarding, security, bootstrap, tls, client-delivery]
last_audit: 2026-11-25
---

# ADR-0009: VDS Onboarding Pipeline, Day-1 Access & Client Delivery Boundaries

- **Status:** Accepted
- **Date:** 2026-11-25
- **Builds on:** [ADR-0005](0005-node-agent-contract.md), [ADR-0006](0006-onboarding-and-administration-model.md), [ADR-0007](0007-container-images-and-xray-protocol-strategy.md), [ADR-0008](0008-web-admin-panel-and-auth.md)

## Context

[ADR-0006](0006-onboarding-and-administration-model.md) established the two onboarding tiers (self-hosted `nezia-agent bootstrap` and future hosted SaaS) and forbade storing root SSH credentials in VPN client applications. [ADR-0008](0008-web-admin-panel-and-auth.md) delivered the single-node-first Web Admin Panel with `HttpOnly; Secure` cookies and a Zero-Exposure Caddy reverse proxy.

To turn these building blocks into a concrete end-to-end journey for a user who has just rented a fresh (or existing AmneziaVPN) VDS, five operational and product boundaries must be locked:

1. **Day-1 Browser Secure Context:** `HttpOnly; Secure` cookies and `navigator.clipboard` require HTTPS or `localhost`. How does a self-hoster reach the Web Panel on Day 1 without exposing unhardened ports or forcing domain ownership?
2. **Default Single-VDS Packaging:** Native `systemd` minimizes RAM on Debian 13, whereas Docker Compose provides distro-agnostic reproducibility across Ubuntu/Debian/Rocky VDS hosts.
3. **First-Run Admin Bootstrap:** How is the initial admin account created without printing long-lived default credentials?
4. **Desktop Onboarding UX vs. Building a Custom VPN Client:** Users expect Amnezia-like zero-terminal setup, raising the question of whether Nezia should ship a lightweight desktop bootstrapper or build a full cross-platform VPN client.
5. **Large Protocol Payload Delivery:** Production AWG 3.1 Mode A `vpn://` URIs (with QUIC Initial `I1` packets) exceed 3.6 KB, surpassing the 2,953-byte QR Code v40 binary ceiling.

## Decision

### 1. Day-1 Panel Access: VPN-First Default + Opt-In Domain + Emergency SSH Tunnel

- **Default (Zero-Exposure VPN-First):** `nezia-agent bootstrap` immediately provisions the first admin VPN peer (`admin-device`), emits its `.conf` file and `vpn://` URI, and binds Caddy strictly to the internal VPN gateway IP (`https://<vpn-gw>`, `tls internal`, zero public HTTP/HTTPS ports).
- **Opt-In Public HTTPS (`--domain <fqdn>`):** When a user provides a domain, Caddy obtains a Let's Encrypt certificate automatically, enforces strict rate limits, and recommends enabling TOTP 2FA on first login.
- **Always-Available Emergency Recovery:** Local loopback binding (`127.0.0.1`) allows operators to recover access anytime via `ssh -L 8443:127.0.0.1:8443` (`http://localhost:8443`, a browser Secure Context) if their admin VPN profile is lost.
- **Future Zero-Friction TLS (Milestone 3):** Optional DNS-01 helper subdomains (`*.nodes.nezia.dev` resolving to the private VPN IP `10.200.1.1`) allow VDS hosts to obtain valid Let's Encrypt certificates locally (private keys never leave the user's VDS) without buying a domain or opening ports `80/443`.

### 2. Runtime Packaging: Docker Compose Default, Native `systemd` Supported

- **Default for `nezia-agent bootstrap`:** An all-in-one Docker Compose profile (`postgres:17`, `nezia-api`, `caddy` + static `web/dist`, `nezia-awg` / `nezia-xray`, optional `bot` profile) orchestrated by a host `nezia-agent`, ensuring uniform 60-second setup across mainstream Linux distributions.
- **Native `systemd` profile:** Remains a first-class supported deployment model for resource-constrained hosts and direct kernel DKMS setups (as validated on production `eu-exit-1` / `entry-1`).

### 3. First-Run Admin Setup & Optional Telegram Bot

- **Default First-Run Auth:** `bootstrap` prints a one-time `/setup?token=<ephemeral>` URL (15-minute TTL, single-use) where the operator sets their username, Argon2id password, and optional TOTP in the Web UI. Non-interactive automation may pass CLI flags, and `scripts/create_admin.py` remains the CLI recovery path.
- **Telegram Bot Strictly Optional:** Disabled by default during `bootstrap`; operators may enable it later in Settings or via Compose profile without any upfront Telegram dependency.

### 4. Onboarding Helpers vs. Custom VPN Client Boundary

- **One-Shot Local Installer (`nezia-helper`, Milestone 2):** To match Amnezia's zero-terminal desktop UX without violating ADR-0006, Nezia will ship a small signed desktop utility (Go, zero VPN drivers) that connects via SSH **directly from the user's workstation to their VDS**, runs `bootstrap` or `--adopt`, saves `nezia-admin.conf` locally, opens `/setup`, and exits without persisting SSH credentials.
- **Zero-SSH `cloud-init` Generator (Milestone 2):** A client-side static generator produces provider `User-Data` YAML so fresh VDS instances self-bootstrap without SSH ever being used.
- **Client Delivery via Standard Apps + Subscription/Deep-Link Endpoint (Milestone 2):** Nezia will provide a `/sub/<token>` subscription and 1-click deep-link page compatible with `AmneziaWG`, `AmneziaVPN`, `Happ`, `Hiddify`, and `v2rayTun`. For payloads > 2,900 bytes (e.g., AWG 3.1 Mode A), `.conf` download and pure `vpn://` copy are primary; QR codes are rendered only when payload size fits within QR v40 limits.
- **Explicit Non-Goal (v1.x):** Building a proprietary cross-platform VPN client app (Wintun / Apple `NEPacketTunnelProvider` / Android `VpnService` / App Store distribution) is explicitly out of scope for v1.x. If future Tier-0 B2C SaaS demands a branded client, it must be a thin consumer of the Subscription/Client API only—never an SSH administrator.

### 5. Pre-Launch Independence from Public Domain/Hosting

- Development and E2E testing of Milestones 1–2 do **not** require a dedicated public domain (`nezia.dev`) or hosted infrastructure. Scripts and container images can be served from the existing Gitea/GitHub repository and container registry (`ghcr.io` or self-hosted registry) via raw URLs, with a public domain introduced only for OSS launch ergonomics and Milestone 3 (`*.nodes.nezia.dev`).

## Consequences

- **Positive:**
  - Zero-Trust invariant preserved end-to-end: root SSH credentials never persist on phones, workstations, or the Management Plane database.
  - Self-hosters need zero accounts, zero Telegram tokens, and zero domains to stand up a hardened VPN + Web Panel in under two minutes.
  - Avoids a 50x scope trap of maintaining OS-level VPN drivers and app-store compliance while delivering 90% of native-app convenience via Subscription URLs and deep links.
- **Negative / Trade-offs:**
  - Until Milestone 3 (`*.nodes.nezia.dev`), VPN-first users without a custom domain see a one-time self-signed certificate warning on `https://<vpn-gw>`.
  - `cloud-init` users without SSH need either a custom domain or an explicit setup-token/bot delivery channel to retrieve the initial `nezia-admin.conf`.
- **Follow-up Work:**
  - Implement `nezia-agent bootstrap` (Docker Compose + `--adopt` + D-47 profile + `/setup` one-time token) as Milestone 1.
  - Implement `/sub/<token>` client delivery page, `nezia-helper`, and static `cloud-init` generator as Milestone 2.
