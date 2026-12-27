---
title: Configuration & CLI Reference
description: Runtime flags, environment variables, systemd units, SQLite WAL storage, and AES-256-GCM secrets in Nezia 2.0.
---

# Configuration & CLI Reference

Nezia 2.0 ships as two static Go binaries (`CGO_ENABLED=0`, zero runtime dependencies):

- **`nezia`** — Control Plane (`nezia serve`), local privilege-separated agent (`nezia agent`), and operator CLI (`bootstrap`, `backup`, `promote-cp`, `uplinks`, `smart-entry`, `status`, `doctor`, `cps-gen`, `update`, `setup-token`, `service-token`, `enrol-ssh`, `migrate-pg`, `uninstall`, `version`).
- **`nezia-agent`** — pull-only edge agent for remote Exit, Entry, or Relay nodes.

There is **no `.env` file, no PostgreSQL server, and no external Docker Compose stack** required.

---

## 1. Control Plane (`nezia serve`)

Runs strictly as an unprivileged user (`User=nezia`, `0 CAP_NET_ADMIN`, `0 docker.sock`). Every flag also accepts an environment variable fallback:

| Flag | Environment Variable | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `-data-dir` | `NEZIA_DATA_DIR` | `/var/lib/nezia` | Persistent directory for `nezia.db` (SQLite WAL), `master.key`, `certs/`, `pki/`, `backups/`. |
| `-loopback` | `NEZIA_LOOPBACK_ADDR` | `127.0.0.1:8000` | Always-on local HTTP listener for `ssh -L` and **Nezia Helper** tunnels (separated from Fleet mTLS `:8443`). |
| `-agent-sock` | `NEZIA_AGENT_SOCK` | `""` | Unix domain socket path (e.g. `/run/nezia/agent.sock`) for the local privileged `nezia agent`. |
| `-vpn-addr` | `NEZIA_VPN_ADDR` | `""` | VPN-First HTTPS listener (e.g. `10.8.1.1:443`) using internal TLS. |
| `-domain` | `NEZIA_DOMAIN` | `""` | Optional public FQDN enabling automatic Let's Encrypt ACME HTTPS (required for public `/sub/<token>` links). |
| `-mtls-addr` | `NEZIA_MTLS_ADDR` | `""` | Optional TLS 1.3 mTLS listener (e.g. `:8443`) for remote `nezia-agent` fleet nodes. |
| `-log-level` | `NEZIA_LOG_LEVEL` | `info` | Structured `logfmt` (`slog`) level: `debug`, `info`, `warn`, `error`. |
| — | `NEZIA_SERVICE_TOKEN` | `""` | Optional M2M service token (`X-Service-Token`) for out-of-process plugins (ADR-0002). |

---

## 2. Encrypted Settings & Secrets (`AES-256-GCM`)

Runtime settings (such as Telegram Bot integration and public subscription base URL) are configured directly in **Settings** inside the Web Admin Panel and stored encrypted at rest in SQLite (`system_settings`) using a `0600` 32-byte master key at `/var/lib/nezia/master.key`:

| Setting Key | Encrypted | Description |
| :--- | :---: | :--- |
| `telegram_bot_enabled` | no | Hot-toggle for the in-process Telegram Bot (no restart required). |
| `telegram_bot_token` | **yes** | Bot token from `@BotFather`, sealed with `AES-256-GCM`. |
| `telegram_admin_ids` | no | Comma-separated numeric Telegram IDs authorized for admin bot commands and `/weblogin` OTP. |
| `public_domain` | no | Optional Let's Encrypt ACME domain managed from WebUI (*Settings → General*, overridden if `NEZIA_DOMAIN` env is set). |
| `public_sub_only` | no | When `true`, public `:443` serves only `/sub/*` and `/health` to internet IPs while admin routes stay restricted to VPN / loopback. |
| `public_base_url` | no | Public HTTPS origin (e.g. `https://myvpn.dedyn.io`) used when generating `/sub/<token>` links (auto-updated by Domain wizard). |
| `update_check_enabled` | no | Controls periodic GitHub release version checks for Control Plane & fleet agents. |

> **Zero-Trust Key Boundary:** Server VPN private keys (`amneziawg` / `xray`) never enter SQLite and never leave the dataplane host. Only public keys and protocol parameters are reported to the Control Plane.

---

## 3. Operator CLI Commands

```bash
# Bootstrap a fresh VDS (Standalone) or existing AmneziaVPN host (Nezia Lite)
sudo nezia bootstrap [--lite] [--domain vpn.example.com] [--port 45921] [--node-name eu-exit-1]

# Inspect health, dataplane engine, AWG 3.1+ compliance, and host security audit
nezia status

# Issue a fresh one-time Day-1 /setup token (default TTL: 30m)
sudo nezia setup-token -ttl 30

# Fail-closed SHA-256 OTA update with binary self-check & automatic rollback
sudo nezia update [--dry-run] [--version v1.x.y] [--binary nezia|nezia-agent]

# Issue or rotate local M2M / AI-agent X-Service-Token in /etc/nezia/serve.env
nezia service-token ensure

# Export, verify, or restore a full Control Plane bundle (SQLite + master.key + PKI)
runuser -u nezia -- nezia backup export [-data-dir /var/lib/nezia] [-passphrase "..."] [-out backup.nezia-backup.enc]
runuser -u nezia -- nezia backup verify -in backup.nezia-backup.enc [-passphrase "..."]
nezia backup restore -in backup.nezia-backup.enc [-data-dir /var/lib/nezia] [-passphrase "..."] [-promote-cp] [-mtls-addr :8443]

# Clean uninstall (preserves active VPN tunnels when --keep-vpn is passed)
sudo nezia uninstall --keep-vpn [--purge-data]

# Migrate a legacy Nezia 1.x PostgreSQL database into Nezia 2.0 SQLite WAL
sudo nezia migrate-pg --pg-dsn "postgres://..." --sqlite-path /var/lib/nezia/nezia.db
```

---

## 4. Pull-Only Fleet Agent (`nezia agent` / `nezia-agent`)

Remote nodes run `nezia-agent` (zero inbound management ports — outbound HTTPS/mTLS polling only):

| Flag | Environment Variable | Default | Purpose |
| :--- | :--- | :--- | :--- |
| `-endpoint` | `NEZIA_ENDPOINT` (fallback: `NEZIA_AGENT_MP_ENDPOINT`) | — | Control Plane URL (`unix:///run/nezia/agent.sock` locally, or `https://<host>:8443` over mTLS). |
| `-token` | `NEZIA_AGENT_TOKEN` | — | Per-node bearer credential (`0600` in `/etc/nezia/agent.env`). |
| `-ca-cert` | `NEZIA_CA_CERT` (fallback: `NEZIA_AGENT_CA_CERT`) | — | Control Plane mTLS CA certificate path (for remote nodes). |
| `-client-cert` | `NEZIA_CLIENT_CERT` (fallback: `NEZIA_AGENT_CLIENT_CERT`) | — | Per-node mTLS client certificate path. |
| `-client-key` | `NEZIA_CLIENT_KEY` (fallback: `NEZIA_AGENT_CLIENT_KEY`) | — | Per-node mTLS client private key path. |
| `-poll` | — | `30` | Default reconciliation poll interval in seconds (overridden by Control Plane). |

---

## 5. Systemd Units & Backup Paths

- `/etc/systemd/system/nezia.service` — unprivileged `User=nezia`, hardened with `NoNewPrivileges=yes`, `ProtectSystem=strict`, `PrivateTmp=yes`.
- `/etc/systemd/system/nezia-agent.service` — dataplane reconciler holding strictly the capabilities needed for `amneziawg` / `nftables` / Docker adoption.
- `/var/lib/nezia/backups/` — full Control Plane backup bundles (`*.tar.gz` and Argon2id + AES-256-GCM encrypted `*.nezia-backup.enc`, `0600`, auto-rotated to 10 + `pre-restore-*` snapshots) managed via **Settings → Maintenance**, `/api/v1/maintenance/backup*`, or `nezia backup`.
- **Tag-Only Versioning:** Version strings (`v1.x.y`) are injected strictly via `-ldflags` from Git tags into `internal/buildinfo` and are never hardcoded in config files.
