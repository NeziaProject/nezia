---
status: active
version: 2.0
type: guide
context: ci-cd-deployment
tags: [deployment, systemd, sqlite, github-actions, release]
last_audit: 2026-12-26
---

# Deployment Guide (Nezia 2.0)

Nezia 2.0 ships as two static, CGO-free Go binaries (`nezia` and `nezia-agent`)
with an embedded Svelte 5 Web Admin Panel and pure-Go SQLite (WAL) storage.

## Contents

- [1-Command VDS Bootstrap](#1-command-vds-bootstrap)
- [Privilege Separation](#privilege-separation)
- [Nezia Lite (Zero-Downtime Adoption)](#nezia-lite-zero-downtime-adoption)
- [Encrypted Full Backups, Restore & Migration](#encrypted-full-backups-restore--migration)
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
`ssh -L 8000:127.0.0.1:8000` fallback ready.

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

## Encrypted Full Backups, Restore & Migration

Nezia provides a fail-closed, single-bundle Control Plane backup and restore workflow via the **Web Admin Panel** (*Settings → Maintenance*), **HTTP API** (`/api/v1/maintenance/backup*`), and **CLI** (`nezia backup`).

Each bundle packages:
- A consistent online SQLite snapshot (`VACUUM INTO`, zero downtime),
- `/var/lib/nezia/master.key` (`AES-256-GCM` settings & TOTP sealing key),
- `/var/lib/nezia/pki/*` (Control Plane mTLS CA & server TLS certificates), and
- A SHA-256 `manifest.json` covering every archived file.

### Optional Client-Side Encryption (`Argon2id + AES-256-GCM`)

Supply a passphrase in the WebUI or `-passphrase` in the CLI to seal the entire bundle as `.nezia-backup.enc` (`NZBK1` format: Argon2id KDF `t=3, m=64 MiB, p=1` + `AES-256-GCM`). Local server backups under `/var/lib/nezia/backups/` are written with `0600` permissions and rotated automatically (retaining the latest 10 bundles plus all `pre-restore-*` safety snapshots).

### CLI Backup, Verification & Restore

```bash
# 1. Export an encrypted full Control Plane backup (no downtime; works on minimal Debian 13 without sudo)
runuser -u nezia -- nezia backup export \
  -data-dir /var/lib/nezia \
  -passphrase "<strong-passphrase>" \
  -out /var/lib/nezia/backups/nezia-prod.nezia-backup.enc

# 2. Verify SHA-256 manifest + SQLite PRAGMA integrity_check before relying on a backup
runuser -u nezia -- nezia backup verify \
  -in /var/lib/nezia/backups/nezia-prod.nezia-backup.enc \
  -passphrase "<strong-passphrase>"

# 3. Restore on the same host or onto a fresh Control Plane server
# Automatically creates a pre-restore-*.tar.gz safety snapshot first (auto-chowns /var/lib/nezia when run as root)
systemctl stop nezia
nezia backup restore \
  -data-dir /var/lib/nezia \
  -in /var/lib/nezia/backups/nezia-prod.nezia-backup.enc \
  -passphrase "<strong-passphrase>"
systemctl start nezia
```

> **WebUI Restore:** Uploading a `.tar.gz` or `.nezia-backup.enc` bundle in *Settings → Maintenance* runs fail-closed verification first, displays the manifest summary (version, timestamp, file count), requires explicit confirmation, writes a `pre-restore` snapshot, and triggers a graceful service restart.

### Off-Site Backups (S3-Compatible & Telegram)

- **S3-Compatible Object Storage (*Settings → Maintenance*):** configure any AWS S3, Cloudflare R2, MinIO, Backblaze B2, or Yandex Object Storage bucket with `AES-256-GCM`-sealed credentials and bundle passphrase, `path-style` or virtual-host addressing, independent `daily`/`weekly` scheduling, and automatic retention pruning (`keep_last`).
- **Telegram Admin Delivery (*Settings → Telegram Bot*):** trigger `/backup` on demand or schedule `daily`/`weekly` Argon2id + AES-256-GCM encrypted bundles straight to admin chats.

### 1-Click Control Plane & Fleet Agent OTA Updates

In *Settings → Updates & Protocol*:
- **Control Plane OTA:** when a local privileged `nezia-agent` (`>= v1.6.0`, `cp-ota` capability) runs alongside `nezia.service`, clicking **1-Click Upgrade (OTA)** downloads the official GitHub release archive, verifies SHA-256 against `checksums.txt`, self-checks `nezia version`, atomically replaces `/usr/local/bin/nezia`, posts its report, and restarts `nezia.service` automatically. CLI fallback remains `sudo nezia update`.
- **Fleet Agent OTA:** agents `>= v1.3.0` upgrade individually (**Upgrade**) or in batch (**Upgrade All**) over pull-only `/agent/v1` with fail-closed SHA-256 verification and automatic rollback.
- **Legacy pre-`v1.11.2` Remote Agent Unit Refresh (optional):** Remote nodes enrolled before `v1.11.2` shipped with `ProtectSystem=full` and without `SuccessExitStatus=75 76` / `RestartForceExitStatus=75 76`, so OTA still succeeds via `Restart=always` but systemd logs `Failed with result 'exit-code'` and blocks automatic drop-in self-heal. `nezia doctor --fleet` flags such hosts with a non-fatal hint; run this one-liner once via SSH on the node to install the modern drop-in:
  ```bash
  sudo mkdir -p /etc/systemd/system/nezia-agent.service.d && sudo tee /etc/systemd/system/nezia-agent.service.d/nezia-ota.conf >/dev/null <<'EOF'
  [Service]
  SuccessExitStatus=75 76
  RestartForceExitStatus=75 76
  ProtectSystem=no
  ProtectHome=no
  NoNewPrivileges=no
  CapabilityBoundingSet=
  CapabilityBoundingSet=~
  ReadWritePaths=-/etc/nezia -/etc/nezia-agent -/etc/nftables.d -/var/lib/nezia-agent
  EOF
  sudo systemctl daemon-reload && sudo systemctl restart nezia-agent
  ```

### Zero-Downtime Control Plane Migration

1. Export an encrypted bundle from the source Control Plane (WebUI *Settings → Maintenance* or `runuser -u nezia -- nezia backup export`).
2. Bootstrap the destination host (`install.sh` + `nezia bootstrap`), then restore and promote it in one atomic command:
   ```bash
   nezia backup restore \
     -in nezia-prod.nezia-backup.enc \
     -passphrase "<strong-passphrase>" \
     -promote-cp \
     -mtls-addr :8443
   ```
   `-promote-cp` preserves the Fleet Root CA (`ca.crt`/`ca.key`), archives the stale leaf mTLS cert so a fresh cert with the new host's IP/DNS SANs is issued on startup, clears `cp_ota_node_id`, re-enrols the local `nezia-agent` (`-enrol-local=true`), fixes `/var/lib/nezia` ownership, and restarts `nezia` + `nezia-agent`.
3. Migrate all remote fleet agents fail-closed without SSH from the source Control Plane WebUI (*Settings → Security → Migrate Fleet Control Plane*) or via `POST /api/v1/fleet/rebind-cp` with `{"new_url":"https://<new-cp-ip>:8443"}` — each agent probes the new Control Plane before touching `/etc/nezia/agent.env` and restarts cleanly.

## Migrating from Nezia 1.x (PostgreSQL)

Nezia 2.0 includes a zero-dependency migrator preserving Argon2id password
hashes, TOTP secrets, agent tokens, peers, relays, and traffic counters:

```bash
nezia migrate-pg --pg-dsn "postgres://..." --sqlite /var/lib/nezia/nezia.db --dry-run
nezia migrate-pg --pg-dsn "postgres://..." --sqlite /var/lib/nezia/nezia.db
```

## Release Pipeline & Verification

Tagged releases (`v1.*`) are built by GitHub Actions using **GoReleaser v2**
(`linux/amd64`, `linux/arm64`, `.tar.gz`, `.deb`, `.rpm`) with:

- SHA-256 `checksums.txt`,
- **Keyless Sigstore Cosign** signatures (`.bundle`),
- **SPDX SBOM** (`*.spdx.json`), and
- **SLSA Build Provenance** (`actions/attest-build-provenance`).
