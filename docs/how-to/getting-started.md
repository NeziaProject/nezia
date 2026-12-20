---
title: Getting Started
description: Step-by-step onboarding for Nezia — Nezia Helper desktop companion, fresh VDS bootstrap, Nezia Lite & legacy AWG upgrade, relays, and Amnis routers.
---

# Getting Started with Nezia

Choose the scenario that matches your server. Every path keeps your management
panel off the public internet by default (**Zero-Exposure**) and takes **under 2 minutes**.

---

## Option A: Zero-Terminal Setup via Nezia Helper (Recommended for Beginners)

If you prefer not to type SSH commands, download the portable **[Nezia Helper](https://github.com/NeziaProject/nezia-helper/releases)** executable for Windows, macOS, or Linux (no installation, no UAC prompt, no VPN drivers):

1. Launch `nezia-helper` — your browser opens a clean local **RU / EN** companion on `127.0.0.1`.
2. Enter your VDS IP and SSH password or key → click **Check Server**:
   - Inspects OS, kernel, RAM, existing `AmneziaVPN` / `AWG` / `Xray` containers, legacy AWG `< 3.1` risks, and any installed Nezia instance.
3. Click **Install Nezia** (or **Open Panel (SSH Tunnel)** / **Update Nezia** if Nezia is already installed).
4. Click **Open Nezia Panel** — Nezia Helper keeps an encrypted temporary SSH tunnel open straight to `/setup`. Click **Finish & Wipe RAM** when done.

---

## Scenario 1: Fresh Linux VDS (60 Seconds via SSH)

**Best for:** a clean Debian 13 or Ubuntu 24.04 server (`amd64` or `arm64`).

1. **Install Nezia** (single static binary, pure-Go SQLite, native AmneziaWG 3.1+ Mode A):
   ```bash
   curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
     | sudo bash
   ```
   - Want automatic HTTPS on your own domain? Append `-s -- --domain vpn.example.com`.
   - Want a fixed UDP port? Append `-s -- --port 45921`.

2. **Open the Web Admin Panel:**
   - **With `--domain`:** open the printed `https://vpn.example.com/setup?token=...` link.
   - **Without a domain (Zero-Exposure default):** open a temporary SSH tunnel from your computer:
     ```bash
     ssh -L 8443:127.0.0.1:8443 root@<YOUR-VDS-IP>
     ```
     Then open `http://127.0.0.1:8443/setup?token=...` and set your admin password.

3. **Create your first VPN client (3 clicks):**
   - Click **New Config** on Overview → choose **Phone / PC (Standard)** → enter a name → **Create**.
   - Import into your VPN app (recommended order):
     1. **#1 DefaultVPN** *(recommended; available in the RU App Store; `vpn://`, AWG 3.1+, Relays)*
     2. **#2 AmneziaVPN** *(universal `vpn://` & Multi-QR; note RU iOS App Store restriction)*
     3. **#3 AmneziaWG** *(**`.conf` files only** — no `vpn://` or Multi-QR)*

4. **Verify health anytime:**
   ```bash
   nezia status
   nezia doctor
   ```

---

## Scenario 2: Nezia Lite (Existing AmneziaVPN Server & Legacy AWG `< 3.1` Upgrade)

**Best for:** you already installed AmneziaWG or Xray via the AmneziaVPN app and want a modern Web Admin Panel, monthly traffic stats, and `/sub` links **without recreating keys**.

1. Run bootstrap in Lite mode (or let **Nezia Helper** enable it automatically):
   ```bash
   curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
     | sudo bash -s -- --lite
   ```
2. Nezia automatically detects your existing `amnezia-awg` / `amnezia-awg2` / `amnezia-xray` containers, imports existing peers with real names (`Safe-Merge`, never pruning unknown keys), and leaves Docker networking intact (`D-47 docker-safe`).
3. **Upgrading Legacy AWG `< 3.1` (`1.0` / `1.5` / `2.0`) with Zero Downtime:**
   - Any AWG `< 3.1` instance is flagged **Critical** (high risk of IP/VDS blocking by DPI).
   - Click **Upgrade to AWG 3.1+** on the dashboard: Nezia generates a self-contained script to spin up a parallel **AWG 3.1+ Mode A** interface on a separate UDP port (keeping the old container online), clones your peers for smooth config rollout, and lets you remove the legacy container once users have switched.
4. **Zero lock-in:** if you ever decide to remove Nezia, your VPN keeps running:
   ```bash
   sudo nezia uninstall --keep-vpn
   ```

---

## Scenario 3: Add a Second Server, L4 Relay, or Smart Entry

**Best for:** multi-node fleets, hiding a foreign exit IP behind a local L4 Relay, or splitting local/foreign traffic via Smart Entry.

1. Open **Nodes → Add Node** in the Web Admin Panel.
2. Choose **SSH Auto (Probe First)**, enter host/user/SSH key, and click **Probe Server**:
   - Nezia inspects OS, kernel, RAM, `amneziawg` module, and existing containers, and pins the server's **SHA-256 SSH host key** (TOFU).
3. Select the role (`Standalone`, `Exit Node`, `Smart Entry`, or `L4 Relay`) and click **Enrol**.
   - SSH credentials are used once and wiped from RAM; afterwards `nezia-agent` pulls state outbound over TLS 1.3 mTLS (`/agent/v1`).
4. For lightweight transit without an agent, open **Nodes → Add Relay** and copy the generated **Mode A (L4 Relay)** or **Mode B (Smart Entry + Amnis ULM 2.0)** script.

---

## Scenario 4: Connect a Home Router (`Amnis` on Keenetic / OpenWrt)

1. Click **New Config** → select **Amnis Router (Keenetic / OpenWrt)** (`MTU=1340`, `Keepalive=25`).
2. Open the created peer → switch to the **Amnis Router** tab.
3. Copy and run on your router:
   - `amnis vpn set '<vpn://...>'` (automatically includes `--relay` if an L4 relay is active),
   - `amnis vpn add '<sub-url>'` for ETag-cached JSON v2 route/relay sync,
   - optional **Auto-Failover** and **Site-to-Site (`AMNIS_S2S`)** LAN subnets.

---

## Scenario 5: Free Domain & Auto-HTTPS (Let's Encrypt) in 2 Minutes

By default Nezia runs in **Zero-Exposure** mode (ports `80`/`443` stay closed to the internet). If you want end users to open revocable `/sub/<token>` links over trusted HTTPS without browser warnings:

1. **Get a free PSL-listed domain** (dedicated Let's Encrypt rate limit — avoid `nip.io` / `sslip.io`):
   - **[deSEC](https://desec.io/)** (`*.dedyn.io`, recommended) or **[DuckDNS](https://www.duckdns.org/)** (`*.duckdns.org`).
2. Point the domain's **A record** to your Control Plane server IP and make sure **TCP port `443`** is open in your VDS firewall (port `80` is optional — used automatically if free for HTTP-01 and HTTP→HTTPS redirect; otherwise Nezia uses **TLS-ALPN-01** on `:443`).
3. Open **Settings → General → Domain & Auto-HTTPS** in the Web Admin Panel:
   - Switch to **Domain + Let's Encrypt HTTPS**, enter your domain, and click **Check DNS**.
   - Keep **Public `/sub/*` only** enabled (recommended): end users open `https://<domain>/sub/<token>` with a green Let's Encrypt certificate, while the Admin Panel returns `404` on public IPs and stays reachable only inside VPN or via **Nezia Helper**.
   - Click **Enable HTTPS & Restart** — no manual SSH or `/etc/nezia/serve.env` edits required.

---

## Keeping Nezia & Protocols Up to Date

Open **Settings → Updates & Protocol** in the Web Admin Panel (or click **Update Nezia** in **Nezia Helper**):
- **Control Plane updates:** `sudo nezia update` verifies SHA-256 against `checksums.txt`, self-checks the binary, and rolls back automatically on error.
- **Protocol evolution:** view every node's agent & `amneziawg` version and adapt future protocol parameters (`ExtraParams`) cleanly with bulk `migrate-configs`.

---

## Using Nezia with AI Coding Agents

- Machine-readable index: [`llms.txt`](https://github.com/NeziaProject/nezia/blob/main/llms.txt)
- Operational agent skill: [`skills/nezia/SKILL.md`](https://github.com/NeziaProject/nezia/blob/main/skills/nezia/SKILL.md)
- Contributor invariants: [`AGENTS.md`](https://github.com/NeziaProject/nezia/blob/main/AGENTS.md)
