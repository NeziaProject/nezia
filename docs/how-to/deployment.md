---
status: active
version: 2.0
type: guide
context: ci-cd-deployment
tags: [deployment, systemd, sqlite, github-actions, release]
last_audit: 2026-12-19
---

# Deployment Guide (Nezia 2.0)

Nezia 2.0 ships as two static, CGO-free Go binaries (`nezia` and `nezia-agent`)
with an embedded Svelte 5 Web Admin Panel and pure-Go SQLite (WAL) storage.

## Contents

- [1-Command VDS Bootstrap](#1-command-vds-bootstrap)
- [Privilege Separation](#privilege-separation)
- [Nezia Lite (Zero-Downtime Adoption)](#nezia-lite-zero-downtime-adoption)
- [Online Backups & Restore](#online-backups--restore)
- [Migrating from Nezia 1.x (PostgreSQL)](#migrating-from-nezia-1x-postgresql)
- [Release Pipeline & Verification](#release-pipeline--verification)

## 1-Command VDS Bootstrap

On a fresh Debian 13 / Ubuntu 24.04 server (x86_64 or arm64), run:

```bash
curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
  | sudo bash
```

Optional flags can be passed after `--`:

- `--domain vpn.example.com` — opt-in automatic ACME HTTPS instead of VPN-first Zero-Exposure access.
- `--port 45921` — pin a specific UDP port for AmneziaWG 3.1+ Mode A.
- `--lite` / `--adopt` — adopt an existing `amnezia-awg` / `awg3` / `amnezia-xray` Docker container with `Safe-Merge` and `D-47 docker-safe` rules.

The bootstrapper installs `nezia.service` (unprivileged) and `nezia-agent.service`,
prints a single-use 15-minute `/setup?token=...` link, and keeps an emergency
`ssh -L 8443:127.0.0.1:8443` fallback ready.

## Privilege Separation

- **`nezia.service` (`nezia serve`)** runs as unprivileged user `nezia` with zero
  network or Docker privileges. It serves HTTPS/ACME/mTLS, REST + SSE API, the
  embedded Svelte 5 PWA, SQLite (WAL), and the optional built-in Telegram bot.
- **`nezia-agent.service` (`nezia agent`)** holds minimal dataplane privileges
  and pulls desired state over a local Unix socket (`/run/nezia/agent.sock`) or
  TLS 1.3 mTLS (`/agent/v1`). Server VPN private keys never enter SQLite.

## Nezia Lite (Zero-Downtime Adoption)

To adopt an existing AmneziaVPN container without disrupting active clients:

```bash
sudo nezia bootstrap --lite
```

`Safe-Merge` imports externally created peers instead of pruning them, and
`sudo nezia uninstall --keep-vpn` removes Nezia cleanly while leaving the VPN
container untouched.

## Online Backups & Restore

SQLite WAL hot backups run via `VACUUM INTO` from the Web Admin Panel
(*Settings → Maintenance → Run Backup Now*) or via `POST /api/v1/maintenance/backup`.
Backups are stored in `/var/lib/nezia/backups/nezia-<timestamp>.db` (`0640`).

To restore onto a clean host:

```bash
sudo systemctl stop nezia
sudo cp /var/lib/nezia/backups/nezia-<timestamp>.db /var/lib/nezia/nezia.db
sudo rm -f /var/lib/nezia/nezia.db-wal /var/lib/nezia/nezia.db-shm
sudo chown nezia:nezia /var/lib/nezia/nezia.db
sudo systemctl start nezia
```

## Migrating from Nezia 1.x (PostgreSQL)

Nezia 2.0 includes a zero-dependency migrator preserving Argon2id password
hashes, TOTP secrets, agent tokens, peers, relays, and traffic counters:

```bash
nezia migrate-pg --pg-dsn "postgres://..." --sqlite /var/lib/nezia/nezia.db --dry-run
nezia migrate-pg --pg-dsn "postgres://..." --sqlite /var/lib/nezia/nezia.db
```

## Release Pipeline & Verification

Tagged releases (`v2.*`) are built by GitHub Actions using **GoReleaser v2**
(`linux/amd64`, `linux/arm64`, `.tar.gz`, `.deb`, `.rpm`) with:

- SHA-256 `checksums.txt`,
- **Keyless Sigstore Cosign** signatures (`.bundle`),
- **SPDX SBOM** (`*.spdx.json`), and
- **SLSA Build Provenance** (`actions/attest-build-provenance`).
