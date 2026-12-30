---
name: nezia
description: >-
  Deploy, diagnose, upgrade, and extend Nezia 2.0 (self-hosted AmneziaWG 3.1+
  VPN Control Plane, pull-only node agent, Svelte 5 PWA, and Amnis router
  integration). Use when operating a Nezia server or fleet, onboarding VDS
  nodes, adapting new AmneziaWG protocol parameters, or contributing code.
---

# Operating & Developing Nezia 2.0 Safely

Nezia 2.0 enforces **Zero-Exposure by default** and **Privilege Separation** (`nezia serve` is unprivileged; `nezia-agent` owns dataplane reconciliation over `/agent/v1`). Always inspect state read-only first, prefer built-in CLI/API paths over ad-hoc shell edits, and confirm destructive changes with the human operator.

## 1. Read-Only Diagnostics First

Before proposing any mutation on a live server:

```bash
nezia version
nezia status   # auto-detects NEZIA_LOOPBACK_ADDR and prints Control Plane Access (VPN URL + ssh -L + mTLS)
nezia doctor
systemctl is-active nezia nezia-agent
journalctl -u nezia -u nezia-agent --since "6 hours ago" -p warning --no-pager -n 30
```

## 2. Common Operational Workflows

- **Fresh single-VDS install:** run `wget -qO- https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | bash` (interactive RU/EN wizard with local probe, plain-language role/RU↔NL bridge guidance, `Userspace`/`Kernel DKMS`/`Nezia Lite`/`Host Safe-Merge`/`Agent-Only` matrix, per-node randomized AWG 3.1+ Mode A with `ContentPaddingAddition` + `I1`–`I5` + `MTU=1340` + native `nft`/MSS clamping, `UDP 443` + 1200–1248 B QUIC or random `30000–60000` + DTLS 1.2, and terminal QR Day-1 handoff; pass `--non-interactive` with flags for unattended runs).
- **Offline CPS `I1` generation:** use `nezia cps-gen --preset quic|dtls|dns|stun [--sni host]` or `POST /api/v1/tools/cps-generate` (RFC 9000 §14.1+§7.3 1200–1248 B QUIC v1 Initial with ALPN `h3`, DTLS 1.2, DNS, STUN; random neutral HTTP/3 SNI pool by default; warns on domestic `.ru` SNI).
- **Safe OTA upgrade (Control Plane or Agent):**
  1. Control Plane: click **1-Click Upgrade (OTA)** in WebUI *Settings → Updates & Protocol* (`POST /api/v1/system/updates/upgrade-control-plane`, executed by the local `cp-ota`-capable `nezia-agent` with fail-closed SHA-256 verification and `systemctl restart nezia.service`), or over SSH run `sudo nezia update --dry-run` followed by `sudo nezia update` and confirm via `nezia status`.
  2. Remote Agents (`>= v1.3.0`): trigger 1-click pull-only SHA-256 OTA from WebUI *Settings → Updates & Protocol* (`POST /api/v1/nodes/{id}/upgrade-agent`) — agents verify `checksums.txt`, self-check `version`, replace atomically, and restart via systemd (`EX_TEMPFAIL`). Older agents (`< v1.3.0`) upgrade once via `install.sh --agent-only && systemctl restart nezia-agent.service`.
- **Protocol evolution (AWG 3.1+ -> 3.2+/4.0):**
  - Check node readiness via `GET /api/v1/system/updates` (or WebUI *Settings -> Updates & Protocol*).
  - To test or roll out new obfuscation keys without DB migrations, use `PATCH /api/v1/nodes/{id}/protocol` (`extra_params` map — reserved keys like `PrivateKey` are rejected server-side).
- **Adding a remote fleet node & turnkey AWG 3.1+ setup:** use the 2-step probe-first SSH flow (`POST /api/v1/nodes/ssh/probe` to pin the SHA-256 host key and detect `kernel_headers_available`, then `POST /api/v1/nodes/ssh/bootstrap` with optional `auto_harden`, `auto_setup_awg`, `awg_engine` (`kernel`|`userspace`), `upgrade_kernel_and_reboot`, `awg_port`, `awg_i1`, and `target_exit_node_id`) or manual `nezia-agent` enrolment. Never persist root SSH credentials. On existing clean nodes, deploy AmneziaWG 3.1+ Mode A zero-SSH via `POST /api/v1/nodes/{id}/setup-awg` (`engine: "userspace"` works without kernel headers or reboot; `engine: "kernel"` with `upgrade_kernel_and_reboot: true` requires explicit operator consent); failures persist in `awg_setup_error`. Server private keys stay strictly on the VDS.
- **Multi-interface nodes, Stealth Source-IP ACL, Kernel Routes & Roam Mesh:** `nezia-agent` discovers `/etc/amnezia/amneziawg/*.conf` and `/etc/wireguard/*.conf`, automatically reconciles Linux kernel routes (`ip route replace/del`) during hot-sync for peer `routed_cidrs` outside the interface subnet, and isolates `infra`/uplink interfaces from host WebUI/SSH and unauthorized inter-tunnel forwarding (`table inet nezia_input` `input` + `forward policy drop`). Set per-interface `manage_mode` (`managed` / `safe_merge` / `readonly`), `network_role` (`vpn` / `home` / `roam` / `infra`), and Stealth Source-IP ACL (`allowed_sources` CIDRs via `DesiredState.PortACLs`) via `PATCH /api/v1/nodes/{id}/interfaces/{name}`. Configure P2P, cross-network CIDR bridges, and TCP MSS clamping declaratively via `PUT /api/v1/nodes/{id}/mesh`.
- **Declarative Fleet mTLS (`:8443`) & Zero-SSH Control Plane Migration:** Enable/disable `:8443` via `PUT /api/v1/settings/mtls` (or `--mtls-addr :8443`). When migrating a Control Plane to a new server, run `nezia backup restore -in <bundle> --promote-cp` (or `nezia promote-cp`) to preserve Root CA while rotating the leaf mTLS cert, then migrate remote agents fail-closed via `POST /api/v1/fleet/rebind-cp` (probes target URL before mutating `agent.env`).
- **Mode B Smart Entry & Zero-Trust Multi-Exit Backbone (ADR-0012):** Link Entry → Exit in 1 click via `POST /api/v1/nodes/{id}/uplinks/link` or `nezia uplinks link` (Entry generates its Curve25519 key locally, enables `awg-quick@<uplink>` in systemd for cold boots, Exit Stealth ACL auto-admits Entry IP, `table 100` enforces `blackhole` kill-switch + hysteresis failover). Manage the embedded Go DNS Engine (`:5353` DoH/DoT + `SO_MARK=0x10`, non-destructive `table inet brain`) and 17 Amnis ULM 2.0 lists via `/api/v1/nodes/{id}/smart-entry{,/sync,/probe}` (evaluating both active catalog lists and custom rules), `POST /api/v1/tools/ulm-preview`, or `nezia smart-entry <status|enable|sync|lists>`.
- **Amnis router onboarding:** create a peer with `device_type: "router"` (`MTU=1340`, `Keepalive=25`), issue a `/sub/<token>` link (supports `GET /sub/<token>?format=json` with `ETag`/`304`), and use the generated `amnis vpn set` / `amnis vpn add` / `amnis route add` commands.
- **Auto-HTTPS, Control Plane Access & Free Domain (Zero-SSH):** WebUI *Settings → General* (`GET /api/v1/settings/domain`, `POST /api/v1/settings/domain/{check,apply}`) displays copy-ready VPN/SSH access instructions (excluding `infra` interfaces) and configures Let's Encrypt with a PSL-listed domain (`*.dedyn.io`, `*.duckdns.org` — avoid `nip.io`/`sslip.io`). Prefer `public_sub_only: true` so `/sub/<token>` and `/invite/<code>` work over public HTTPS while the admin panel stays VPN/loopback-only.
- **Invites & Safe CRUD:** Issue shareable invite links via WebUI (*Users → Invites*), Telegram Bot (`🎟 Invites`), or `POST /api/v1/invites`. Users redeem invites in 1 click via `https://t.me/<bot>?start=inv_<code>` or `GET/POST /invite/<code>` (atomic `BEGIN IMMEDIATE` slot claim, idempotent per user). Manage user profiles/limits via `PATCH /api/v1/users/{id}`, node settings/renames via `PATCH /api/v1/nodes/{id}`, peer expiry (`expires_at`/`extend_days`) via `PATCH /api/v1/peers/{id}`, and approve pending requests (`PATCH /api/v1/requests/{id}`) with automatic peer provisioning.
- **Host security audit & Zero-SSH OpenSSH hardening:** `nezia-agent` and `nezia doctor` inspect effective OpenSSH settings (`sshd -T` + `ssh.socket`), root keys, exposed non-loopback `:8443` without `nftables` source-IP allowlist (**CRITICAL**), `nezia_mesh` vs external `forward policy drop` conflicts, and AWG 3.1+ compliance (`ContentPaddingAddition`, QUIC `I1 >= 1200 B`). Zero-SSH hardening (`POST /api/v1/nodes/{id}/harden-ssh`) writes `/etc/ssh/sshd_config.d/00-nezia-hardening.conf` (winning over `50-cloud-init.conf`), syncs `nftables`/`UFW` **before** reloading `sshd` (fail-closed), updates `ssh.socket` and Fail2Ban (`backend = systemd`, `nftables-multiport`), and rolls back on error.
- **Fleet Watchdog & Telegram Alerts:** Control Plane runs a 30s heartbeat watchdog (`node.offline` -> `node.online`), edge-triggered `node.reconcile_error` -> `node.reconcile_recovered`, `node.audit_warn`, and 6h `update.available` release notifications.
- **Peer classification (`standard` / `router` / `infra`):** Adopted backbone, relay, and site-to-site peers are auto-classified as `infra` (owned by an admin user, excluded from client/user monthly traffic totals) and can be reclassified via `PATCH /api/v1/peers/{id}` (`device_type`).
- **Safe node deletion & fleet management:** `GET /api/v1/nodes` marks the active local Control Plane host with `is_control_plane: true` and `DELETE /api/v1/nodes/{id}` refuses to delete it (`409 Conflict`). Secondary nodes require exact-name confirmation in WebUI `NodesPage`.
- **Programmatic / AI-Agent Workflows (`nezia login`, `nezia doctor --fleet`, `nezia fleet link`, `nezia plan/apply`, `nezia mcp` — ADR-0013):**
  - Run `TOK=$(nezia service-token ensure)` on the Control Plane host, then configure the remote thin CLI on your workstation via `nezia login https://10.8.1.1 -token "$TOK" -insecure-vpn` (stores `0600` `~/.config/nezia/context.yaml`; local CP runs auto-detect `/etc/nezia/serve.env`).
  - Run zero-SSH 6-stage diagnostics with `nezia doctor --fleet --json`, link Entry ↔ Exit in 1 step with `nezia fleet link -from ru-entry-1 -to nl-home -role backup-exit -preset dtls -json`, preview/apply declarative YAML or presets with `nezia plan` / `nezia apply`, or expose tools natively to MCP clients via `nezia mcp` (read-only by default; pass `-allow-write` only when mutating actions are approved). Never log or expose tokens outside the host.
- **Full Control Plane backup, verify & restore before risky changes:**
  - CLI (works on minimal Debian 13 without `sudo`): `runuser -u nezia -- nezia backup export -data-dir /var/lib/nezia -passphrase "<secret>" -out backup.nezia-backup.enc`, verify with `runuser -u nezia -- nezia backup verify`, and restore with `nezia backup restore -in backup.nezia-backup.enc -promote-cp -mtls-addr :8443` (automatically stops/restarts `nezia.service` when run as root, creates a `pre-restore-*.tar.gz` snapshot, re-enrols the local agent when `-promote-cp` is set, and fixes `/var/lib/nezia` ownership).
  - HTTP API / WebUI / Telegram / S3: `POST /api/v1/maintenance/backup/{export,verify,restore}`, `GET/DELETE /api/v1/maintenance/backups/{name}`, and S3-compatible off-site backups (`GET/PUT /api/v1/maintenance/s3`, `POST /api/v1/maintenance/s3/{test,upload}` with pure-Go SigV4, `AES-256-GCM` sealed keys, independent `daily`/`weekly` scheduler, and `keep_last` retention pruning in *Settings → Maintenance*), plus on-demand `/backup` and scheduled encrypted backup delivery to admin Telegram chats (*Settings → Telegram Bot*).

## 3. Hard Security Guardrails

- **Never read, print, log, or copy** `/var/lib/nezia/master.key`, server VPN `PrivateKey` files, raw admin session cookies, or unredacted Telegram bot tokens.
- **Never bypass `/agent/v1`** by hand-editing live WireGuard peer lists on managed nodes (reconciliation will revert unmanaged drift unless `safe_merge=true`).
- **Never expose `nezia serve` over plain HTTP** on a public interface — always use VPN-bound HTTPS, `--domain` ACME HTTPS, or `ssh -L` loopback tunneling.

## 4. Contributing Code (AST-Enforced Gates)

When modifying this repository:

- Follow Clean Architecture: `internal/core/*` MUST NOT import `internal/platform/*`, `internal/dataplane/*`, `net/http`, or `database/sql`.
- Keep every non-test `.go` file ≤ 250 lines and prefixed with `// SPDX-License-Identifier: AGPL-3.0-only`.
- Use `log/slog` `NewTextHandler` (`logfmt`) only; justify every `//nolint:<linter>` inline; keep test fixtures strictly RFC 5737 (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`).
- Run all gates before committing:
  ```bash
  task lint && task test && task web:check && task web:test && task web:build && task cross-check
  ```
