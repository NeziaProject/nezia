<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Nezia — Self-Hosted VPN Control Plane &amp; Security Auditor" src="assets/banner-dark.svg" width="100%">
</picture>

<p>
  <strong>English</strong> · <a href="README.ru.md">Русский</a>
</p>

<p>
  <a href="https://github.com/NeziaProject/nezia/releases"><img src="https://img.shields.io/github/v/release/NeziaProject/nezia?include_prereleases&style=flat-square&color=d99b00&label=release" alt="Release"></a>
  <a href="https://github.com/NeziaProject/nezia/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/NeziaProject/nezia/ci.yml?style=flat-square&color=10b981&label=ci" alt="CI Status"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%20%7C%20CGO__ENABLED%3D0-18181c?style=flat-square&logo=go&logoColor=f5b400" alt="Go 1.27"></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/WebUI-Svelte%205%20PWA-18181c?style=flat-square&logo=svelte&logoColor=f5b400" alt="Svelte 5 PWA"></a>
  <a href="docs/explanation/architecture.md"><img src="https://img.shields.io/badge/storage-SQLite%20WAL-18181c?style=flat-square&logo=sqlite&logoColor=10b981" alt="SQLite WAL"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-c2410c?style=flat-square" alt="AGPL-3.0-only License"></a>
</p>

<p>
  <a href="#quick-start">Quick Start</a> ·
  <a href="#interface-preview">Interface Preview</a> ·
  <a href="#key-capabilities">Features</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#recommended-vpn-clients">Clients</a> ·
  <a href="https://neziaproject.github.io/nezia">Documentation</a> ·
  <a href="llms.txt">AI Agents (<code>llms.txt</code>)</a>
</p>

</div>

---

**Nezia** is a single-binary, zero-exposure VPN Control Plane & Security Auditor for **AmneziaWG 3.1+ Mode A** (and optional **Xray VLESS Reality**) with an embedded Svelte 5 PWA, pure-Go SQLite (WAL), pull-only node agents, and native **[Amnis](https://github.com/AmnisProject/amnis)** router integration.

---

## Quick Start

### Option A: Zero-Terminal Desktop Companion (**Nezia Helper** — Windows / macOS / Linux)

Download the portable **[Nezia Helper](https://github.com/NeziaProject/nezia-helper/releases)** executable (no installation, no UAC prompt, no VPN drivers, SSH credentials wiped from RAM on exit):

- **Clean VDS:** installs Nezia Standalone and opens a temporary encrypted tunnel straight to `/setup`.
- **Existing AmneziaVPN / AWG server:** auto-detects containers, enables **Nezia Lite (`Safe-Merge`)**, and guides zero-downtime migration from legacy AWG `< 3.1` to **AWG 3.1+ Mode A**.
- **Existing Nezia server:** one-click **Open Panel (SSH Tunnel)** and verified **Update Nezia** (`nezia update`).

### Option B: 1-Command Interactive SSH Bootstrap (Debian 11–13 / Ubuntu 22.04–24.04, `amd64` / `arm64`)

Works out of the box even on minimal Debian images without `curl` or `sudo`:

```bash
wget -qO- https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | bash
```

*(Non-root users or `curl` users: `curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | sudo bash`.)*

The bilingual **RU/EN** interactive wizard inspects your server (OS, kernel headers, Docker/Amnezia containers, host AWG configs) and guides you through choosing the role (`Standalone`, `Exit`, `Entry`, `Relay`, or `Agent-Only`), engine (`Userspace amneziawg-go` with zero reboot, `Kernel DKMS`, `Nezia Lite Docker`, or `Host Safe-Merge`), per-node randomized AWG 3.1+ Mode A (`ContentPaddingAddition`, `I1`–`I5`, `MTU 1340`, native `nftables` + MSS clamping), port-aligned CPS mimicry (`UDP 443` + RFC 9000 1200–1248 B QUIC or random `30000–60000` + DTLS 1.2), and prints terminal QR codes for instant Zero-`ssh -L` Day-1 access.

Non-interactive / scripted flags (pass after `bash -s --`):
- `--lite` / `--safe-merge` — **Nezia Lite (`Safe-Merge`):** adopt existing `amnezia-awg*`/`amnezia-xray` Docker containers or host configs with zero downtime, `D-47 docker-safe`, and clean `sudo nezia uninstall --keep-vpn`.
- `--engine userspace|kernel|docker --setup-awg --harden --non-interactive` — scripted unattended deployment (add `--ssh-port 5559`, `--stealth-acl <cidr>`, `--upgrade-kernel`, or `--no-default-peer` for backup restore targets).
- **Remote Thin CLI & Built-in MCP (`v1.12`):** `nezia login https://10.8.1.1 -token <tok>`, `nezia doctor --fleet --json`, `nezia fleet link`, `nezia plan` / `nezia apply`, `nezia peer export --qr`, and read-only-by-default `nezia mcp`.
- `--agent-only --cp-url https://<cp>:8443 --token <tok>` — connect a secondary node directly to an existing Control Plane.
- `--domain vpn.example.com` — enable automatic Let's Encrypt HTTPS (default is VPN-first Zero-Exposure access).
- `--port 443` — pin `UDP 443` (auto-pairs with 1200–1248 B QUIC CPS `I1`) or any port in `1024–65535` (default `0` picks a conflict-free random port in `30000–60000` paired with DTLS 1.2).

### Choose Your Guide

- **Clean VDS in 60 seconds:** [Getting Started → Scenario 1](docs/how-to/getting-started.md#scenario-1-fresh-linux-vds-60-seconds)
- **Existing AmneziaVPN / Legacy AWG (`Nezia Lite` & zero-downtime 3.1+ upgrade):** [Getting Started → Scenario 2](docs/how-to/getting-started.md#scenario-2-nezia-lite-existing-amneziavpn-server-zero-downtime)
- **Multi-node fleet, L4 Relay, or Smart Entry:** [Getting Started → Scenario 3](docs/how-to/getting-started.md#scenario-3-add-a-second-server-l4-relay-or-smart-entry)
- **Home router (`Amnis` on Keenetic / OpenWrt):** [Getting Started → Scenario 4](docs/how-to/getting-started.md#scenario-4-connect-a-home-router-amnis-on-keenetic--openwrt)
- **Free domain & Auto-HTTPS (`deSEC` / `DuckDNS` + Let's Encrypt, optional Public `/sub`-only mode):** [Getting Started → Scenario 5](docs/how-to/getting-started.md#scenario-5-free-domain--auto-https-lets-encrypt-in-2-minutes)
- **AI Coding Agents:** point your agent to [`llms.txt`](llms.txt) and [`skills/nezia/SKILL.md`](skills/nezia/SKILL.md).

---

## Interface Preview

![Nezia Web Admin Panel — Overview Dashboard](docs/assets/web-desktop.png)

![Nezia Web Admin Panel — Fleet Telemetry & Security Audit](docs/assets/web-server.png)

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/assets/web-mobile.png" alt="Nezia Mobile-First PWA" width="320" /><br />
      <sub><b>Mobile-First PWA</b> (iOS/Android safe-area &amp; bottom tab bar)</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/assets/sub-delivery.png" alt="Nezia /sub Delivery Page" width="420" /><br />
      <sub><b>Revocable <code>/sub/&lt;token&gt;</code> Delivery</b> (route switcher, <code>.conf</code>, <code>vpn://</code>, Amnis CLI)</sub>
    </td>
  </tr>
</table>

---

## Measured Production Footprint

Measured on a 1 vCPU / 1 GB RAM Debian 13 host managing a 3-node fleet (`entry` + `exit` + `standalone`) with WebUI, SQLite WAL, and built-in Telegram Bot active:

| Metric | Measured Value |
| :--- | :--- |
| **Control Plane RAM (`nezia.service`)** | **~19–25 MiB RSS** (zero PostgreSQL / Docker / Node runtime) |
| **Static Binary Size (`nezia`)** | **~15 MB** (`CGO_ENABLED=0`, embedded Svelte 5 PWA) |
| **Privileges (`nezia serve`)** | Unprivileged user `nezia` (`0 CAP_NET_ADMIN`, `0 docker.sock`) |
| **Supported Dataplane Tiers** | `kernel` (Linux DKMS) → `userspace` (`amneziawg-go` 3.1+) → `docker` (`Nezia Lite`) |

---

## Key Capabilities

- **Privilege-Separated Control Plane & Zero-SSH Fleet Resilience:** `nezia serve` runs unprivileged and never sees server VPN private keys; `nezia agent` / `nezia-agent` pulls declarative desired state over Unix socket or TLS 1.3 mTLS (`/agent/v1`). Declarative Fleet mTLS (`:8443`), per-interface **Stealth Source-IP ACLs** (`PortACLs`), `nezia promote-cp`, and fail-closed Zero-SSH Control Plane migration (`rebind-cp`) keep fleets portable without SSH toil.
- **Declarative Mode B Smart Entry & Zero-Trust Multi-Exit Failover (Amnis ULM 2.0 Parity):** Zero-dependency embedded **Go DNS Engine** (`:5353` DoH/DoT with `SO_MARK=0x10` split-upstream, LRU/TTL + serve-stale cache, synchronous `@vpn_dst` injection, and non-destructive `table inet brain`) paired with 17 built-in Amnis ULM lists, external HTTPS list preview, domain probe, and 1-click **Multi-Exit `table 100` Failover** with on-host keygen, auto-updated Exit Stealth ACLs, and `blackhole` kill-switch.
- **Three-Tier Dataplane & `Nezia Lite` (`Safe-Merge`):** Automatically picks native Linux kernel `amneziawg`, falls back to static `amneziawg-go` 3.1+ on OpenVZ/LXC, or adopts existing Amnezia Docker containers (`amnezia-awg`, `amnezia-awg2`, `amnezia-xray`) with zero downtime.
- **Zero-Downtime Legacy AWG `< 3.1` Migration:** Flags AWG `1.0` / `1.5` / `2.0` as critical DPI/IP blocking risks and provides a guided parallel migration wizard to native **AmneziaWG 3.1+ Mode A** without cutting off active users.
- **Embedded Svelte 5 PWA:** Dark/Light/Auto themes, RU/EN i18n, real-time SSE telemetry, interactive multi-node Host Strip, calendar-month client traffic with Top-5 consumers (auto-excluding `infra`/backbone peers), full safe CRUD drawers & modals (`UserDrawer`, `PeerDrawer` with expiry/extend, `EditNodeModal`, 2-step delete guards), shareable **Invites** (Telegram deep-link & public `/invite/<code>`), 1-click turnkey SSH node onboarding, Zero-SSH OpenSSH hardening & AWG 3.1+ deployment, multi-interface `managed`/`safe_merge`/`readonly` modes, declarative Roam / Home LAN Mesh (`table inet nezia_mesh`), peer delegation/transfer, and native 2-part AmneziaVPN Multi-QR.
- **Industrial Encrypted Backup & Restore (Local, Telegram & S3):** Single-bundle Control Plane export/verify/restore (`VACUUM INTO` SQLite + `master.key` + `pki/*` + SHA-256 manifest) with optional **Argon2id + AES-256-GCM** encryption (`.nezia-backup.enc`), automatic `pre-restore` snapshots, scheduled Telegram admin delivery, and autonomous **S3-compatible off-site backups** (AWS S3, Cloudflare R2, MinIO, Backblaze B2, Yandex) with retention pruning.
- **Day-2 Transit, Watchdog & Host Security Auditor:** Built-in OS & protocol checks (DKMS, BBR, SSH keys, Fail2Ban, Swap, AWG 3.1+ Mode A lint), 30s Fleet Offline/Online Watchdog with edge-triggered Telegram alerts, stateless L4 `nftables` Relays, and Smart Entry scripts with SHA-256 verified **Amnis ULM 2.0** lists.
- **Native `Amnis` Router Integration:** Router peer profile (`MTU=1340`, `Keepalive=25`), `/sub/<token>?format=json` v2 with `ETag`/`304`, relay `failover_endpoints`, `AMNIS_S2S` LAN CIDRs, and copy-paste `amnis` CLI commands.
- **1-Click SHA-256 OTA Updates & Protocol Evolution:** Upgrade both the **Control Plane** (via local privileged agent) and **Fleet Agents** directly from *Settings → Updates & Protocol* with fail-closed SHA-256 verification and automatic rollback, or run `sudo nezia update`; adapt future AmneziaWG `ExtraParams` across peers cleanly.
- **Optional Built-In Telegram Bot 2.1:** Runs in-process with zero extra containers, hot toggle in Settings, `AES-256-GCM` token storage, persistent role-aware `ReplyKeyboard` with explicit **Admin ↔ Client Mode** switching + in-place Bot API 9.4 styled cards, 1-click `/start inv_<code>` invite redemption, 1-tap `CopyText` for invites, `/sub`, & `amnis` CLI, non-destructive `/sub` inspection with explicit rotation, L4 Relay `.conf` route picker, PNG QR codes, `/weblogin` OTP, full admin parity (dashboard, server telemetry & actions, peer filters/wizard/rename/role/transfer, users & limits, invites management, **1-Click Control Plane OTA** & **S3 backup upload**, scheduled encrypted backups, requests, tickets, and `invite.redeemed` / `backup.s3_failed` alerts).

---

## Recommended VPN Clients

Nezia does not build a proprietary VPN client — it generates standard **AmneziaWG 3.1+ Mode A** & **Xray Reality** configs for battle-tested apps:

1. **#1 DefaultVPN** *(Recommended for iOS / RU)* — full `vpn://`, AWG 3.1+, and L4 Relay support on iPhone & iPad; available in the RU App Store ([App Store](https://apps.apple.com/app/defaultvpn/id6744725017)).
2. **#2 AmneziaVPN** — universal `vpn://` & 2-part Multi-QR support across Android ([Google Play](https://play.google.com/store/apps/details?id=org.amnezia.vpn)), Windows/macOS/Linux/APK ([Official Mirror](https://storage.googleapis.com/amnezia/amnezia.org?m-path=/en/downloads)), and non-RU iOS ([App Store](https://apps.apple.com/app/amneziavpn/id1600529900)).
3. **#3 AmneziaWG** — lightweight native WireGuard/AWG client ([App Store](https://apps.apple.com/app/amneziawg/id6478942365) · [Google Play](https://play.google.com/store/apps/details?id=org.amnezia.awg)) *(**`.conf` files only** — does not import `vpn://` links or Multi-QR)*.
4. **#4 [Amnis Router](https://github.com/AmnisProject/amnis)** — policy-based routing & native `/sub` sync on Keenetic and OpenWrt routers.

---

## Architecture

```mermaid
flowchart LR
    Admin["Admin Browser / PWA\nor Nezia Helper"] -->|HTTPS / SSH Tunnel + CSRF| Serve["nezia serve\n(Unprivileged Go 1.27)"]
    Client["DefaultVPN / AmneziaVPN /\nAmneziaWG / Amnis Router"] -->|GET /sub/<token> (JSON v2 + ETag)| Serve
    TG["Telegram Bot (Optional)"] <-->|In-Process go-telegram/bot| Serve

    Serve -->|Split Read/Write WAL| DB[(SQLite WAL)]
    LocalAgent["nezia agent (Local)"] -->|Unix Socket /agent/v1| Serve
    RemoteAgent["nezia-agent (Fleet / Relay / Entry)"] -->|TLS 1.3 mTLS /agent/v1| Serve
```

---

## Supply-Chain Verification

Every tagged release (`v*`) ships with `checksums.txt`, keyless Sigstore Cosign signatures (`checksums.txt.bundle`), SPDX SBOMs (`*.spdx.json`), and GitHub SLSA Build Provenance attestations:

```bash
# 1. Verify SHA-256 checksums
sha256sum -c checksums.txt --ignore-missing

# 2. Verify Keyless Sigstore Cosign signature (OIDC)
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-identity-regexp "^https://github.com/NeziaProject/nezia/.github/workflows/release.yml@refs/tags/v[0-9]+\." \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  checksums.txt

# 3. Verify GitHub SLSA Build Provenance attestation
gh attestation verify nezia_*.tar.gz --repo NeziaProject/nezia
```

## License

Licensed under **GNU AGPL-3.0-only** ([LICENSE](LICENSE)). Commercial or billing extensions remain strictly out-of-process per [ADR-0002](docs/adr/0002-core-license-and-plugin-boundary.md).
