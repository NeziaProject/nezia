---
title: VDS Onboarding Pipeline
description: Zero-exposure Day-1 VDS provisioning via 1-command bootstrap, Nezia Helper desktop companion, and Nezia Lite Safe-Merge.
---

# VDS Onboarding Pipeline

Nezia 2.0 is designed so that deploying a hardened **AmneziaWG 3.1+ Mode A** server takes under 60 seconds — whether via a single SSH command or completely without a terminal using **[Nezia Helper](https://github.com/NeziaProject/nezia-helper)** — while preserving strict Zero-Exposure defaults ([ADR-0009](../adr/0009-vds-onboarding-and-day1-access.md), [ADR-0011](../adr/0011-nezia-v2-unified-go-svelte-sqlite.md)).

---

## 1. Onboarding Paths

```mermaid
flowchart TD
    Start["Operator starts with a Linux VDS"] --> Choice{"Preferred workflow?"}

    Choice -- "No terminal (Windows / macOS / Linux)" --> Helper["Launch portable Nezia Helper\n(TOFU Probe -> Install / Safe-Merge -> SSH Tunnel)"]
    Choice -- "1-command SSH" --> Script["curl .../install.sh | sudo bash\n(Optional: --lite, --domain, --port)"]

    Helper --> Detect{"Existing AmneziaVPN / AWG?"}
    Script --> Detect

    Detect -- "Clean VDS" --> Native["Native Standalone\n(kernel amneziawg DKMS -> amneziawg-go 3.1+)"]
    Detect -- "Existing Docker AWG / Xray" --> Lite["Nezia Lite (Safe-Merge)\n(Zero-downtime adoption + D-47 docker-safe)"]

    Native --> Setup["One-time /setup?token=... via SSH tunnel or --domain\n(Set admin password -> Issue keys / /sub links)"]
    Lite --> Setup
```

---

## 2. Step-by-Step Day-1 Flow

1. **Verified Binary Delivery:** `install.sh` (invoked directly or via **Nezia Helper**) downloads the static `nezia` binary from GitHub Releases, verifies its SHA-256 digest against `checksums.txt` (fail-closed), and installs `/usr/local/bin/nezia`.
2. **Dataplane Tier Auto-Detection:** `nezia bootstrap` probes the host and selects the highest available tier:
   - `kernel` — native Linux `amneziawg` DKMS module (best throughput & lowest latency);
   - `userspace` — bundled `amneziawg-go` 3.1+ (automatic fallback on OpenVZ/LXC or custom kernels);
   - `docker` (`--lite`) — non-destructive **Safe-Merge** over existing `amnezia-awg`, `amnezia-awg2`, or `amnezia-xray` containers.
3. **Privilege-Separated Services:** Installs two systemd units:
   - `nezia.service` (`User=nezia`, SQLite WAL in `/var/lib/nezia`, embedded Svelte 5 PWA, loopback `127.0.0.1:8443`);
   - `nezia-agent.service` (dataplane reconciler communicating with `nezia.service` over a local Unix socket).
4. **Zero-Exposure Day-1 Access:**
   - **Default (No Domain):** The Web Admin Panel listens strictly on loopback (`127.0.0.1:8443`) and optionally on the private VPN gateway (`10.8.1.1:443`). **Nezia Helper** opens a temporary encrypted SSH tunnel straight to `/setup?token=...` automatically, or the operator runs `ssh -L 8443:127.0.0.1:8443 root@<VDS-IP>`.
   - **Opt-In Public HTTPS (`--domain vpn.example.com`):** Automatic Let's Encrypt ACME certificate for public `/sub/<token>` client links and remote web access.
5. **Legacy AWG `< 3.1` Upgrade Safety:** If `Nezia Lite` adopts an older AWG `1.0` / `1.5` / `2.0` server, active clients remain uninterrupted while the dashboard displays a critical DPI-risk alert and guides a zero-downtime parallel migration to **AWG 3.1+ Mode A**.

---

## 3. Day-2 Fleet Expansion (Zero Persistent SSH)

Adding a second VDS (Exit, Entry, or L4 Relay) from **Nodes → Add Node** follows the same zero-persistence boundary:

1. **Read-Only TOFU Probe (`POST /api/v1/nodes/ssh/probe`):** Captures the remote SSH SHA-256 host key fingerprint, OS/kernel/RAM, and existing VPN containers.
2. **One-Shot Pinned Bootstrap (`POST /api/v1/nodes/ssh/bootstrap`):** Connects with the pinned fingerprint, installs `nezia-agent` with an individual mTLS token, wipes SSH credentials from RAM immediately after handshake, and switches permanently to pull-only `/agent/v1` polling.

---

## 4. Comparison: Direct Client-App Setup vs. Nezia 2.0

| Dimension | Client-App Direct VDS Setup | Nezia 2.0 (`Nezia Helper` / `install.sh`) |
| :--- | :--- | :--- |
| **Root SSH persistence** | Often stored in desktop app | **Zero persistence** — wiped from RAM immediately after bootstrap |
| **Runtime footprint** | Docker Engine + VPN containers | **~20–25 MiB RSS** single Go binary + SQLite WAL (or `Nezia Lite` Safe-Merge) |
| **Access control & delivery** | Manual static file sharing | Revocable `/sub/<token>` links, Multi-QR, peer delegation, calendar-month traffic |
| **Protocol & security audit** | Manual checks | Built-in D-47 host auditor, AWG `< 3.1` DPI risk alerts, zero-downtime 3.1+ migration |
| **Router integration** | Manual `.conf` import | Native **Amnis** JSON v2 + `ETag`, L4 Relays, failover, and `AMNIS_S2S` |
| **Exit / vendor lock-in** | Manual cleanup | Clean `sudo nezia uninstall --keep-vpn` leaves active VPN tunnels untouched |
