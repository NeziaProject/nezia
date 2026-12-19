---
status: accepted
version: 1.0
type: adr
context: day2-relay-and-smart-entry
tags: [adr, relay, cascade, entry, onboarding, nftables, ux]
last_audit: 2026-12-06
---

# ADR-0010: Exit-First Day-1 Onboarding & Optional Day-2 Transit (L4 Relay / Smart Entry)

- **Status:** Accepted (2026-12-06)
- **Builds on:** [ADR-0005](0005-node-agent-contract.md), [ADR-0006](0006-onboarding-and-administration-model.md), [ADR-0008](0008-web-admin-panel-and-auth.md), [ADR-0009](0009-vds-onboarding-and-day1-access.md)

## Context

Nezia targets broad self-hosted adoption with fast, low-friction setup. While the production 2-node Wormhole topology (`entry-1` → `eu-exit-1`) proves server-side RU split-routing and censorship resilience, requiring two VDS hosts and multi-node concepts upfront creates a steep barrier for typical users.

Reviewing AmneziaVPN's **Cascade connection (Relay)** (`amnezia-client >= 5.1.1.10`) demonstrated how lightweight an L4 transit hop can be: pure `nftables` UDP DNAT + Masquerade (`prerouting -101`, `postrouting 99`, `fib daddr type local`, `ct status dnat`) on an intermediate Linux host with zero VPN keys, zero decryption, zero MTU/CPU overhead, and no Docker/DKMS requirements.

Combining both ideas unlocks a progressive deployment model:

1. **Day 1 (Exit-First, Zero-Friction):** User deploys Nezia on a single foreign VDS (`standalone`) and connects directly in ~2 minutes. No relay/entry/SmartDNS/mTLS concepts are exposed.
2. **Day 2 (Optional Transit Add-On):** When an ISP blocks the foreign VDS IP, routing degrades, or server-side RU split-routing is desired, the operator adds an intermediate VDS from the Web Panel **without reinstalling or migrating the Management Plane**.

## Decision

### 1. Core Architectural Invariants

- **Management Plane stays on Foreign Exit:** PostgreSQL, `nezia-api`, Web Panel, Bot, user records, and audit logs **never move** onto a transit/relay node (especially not into RU jurisdiction). Any transit node (L4 Relay or L3 Smart Entry) is disposable and replaceable.
- **No shared technical-domain SPOF for VPN endpoints:** Client VPN `Endpoint` defaults strictly to raw IP (direct Exit IP or Relay IP) delivered via `.conf` / `vpn://` / `/sub/<token>`. We explicitly reject shared/third-party DDNS or project-owned wildcard domains for client VPN endpoints to avoid pre-tunnel DNS leaks and centralized single-point-of-failure censorship. (`*.nodes.nezia.dev` in Milestone 3 remains strictly scoped to private VPN Web Panel TLS, never client VPN traffic.)

### 2. Two Transit Modes (Progressive Disclosure on the Server Screen)

The Web Panel exposes `+ Add Relay / Transit` as a progressive-disclosure card/action directly on the **Server** screen (keeping single-node UI clean until a transit node is added). The wizard asks two questions:
1. **Transit server location:** `RU` vs `Non-RU` (sets defaults and hints).
2. **Transit mode:**

| Dimension | Mode A: Lightweight L4 Relay (Default) | Mode B: L3 Smart Entry (Wormhole) |
| :--- | :--- | :--- |
| **Mechanism** | `nftables` L4 DNAT + Masquerade (UDP for AWG, TCP for Xray Reality) | Full AWG 3.1 Mode A termination + AWG 3.1 backbone to Exit |
| **Peer registration** | **Peers stay on Exit VDS** (zero migration) | Peers terminate on Entry (DB/MP stay on Exit) |
| **Keys on transit host** | **Zero (Zero-Knowledge)** — no decryption | Entry server keypair + decrypted L3 routing |
| **VDS footprint** | Minimal Linux (256–512 MB RAM, no Docker/DKMS) | ≥ 1 GB RAM with Docker or AWG 3.1 DKMS |
| **MTU / CPU overhead** | **Zero** | Double tunnel header + double encryption |
| **Server-side RU split** | No (client-side split only) | **Yes** (SmartDNS + `nftables` RU direct exit; works on iOS/routers) |
| **Future Protocol Bridge** | No (same L4 stream end-to-end) | Yes (e.g., Xray TCP ingress → AWG backbone) |
| **Multi-relay / rollback** | Instant; multiple relays can front one Exit | Requires updating client configs to Entry pubkey |

**Location-aware UX defaults:**
- **Non-RU transit:** defaults directly to **Mode A (Lightweight L4 Relay)**; Mode B stays under Advanced.
- **RU transit:** presents both cards clearly — **Mode A** (*15s setup, zero keys in RU, cheapest VDS*) and **Mode B** (*server-side RU split for banks/Gosuslugi without per-device split config*).

### 3. Mode A Deployment Options (Managed + Unmanaged)

1. **Managed Relay (Phase R2, via one-shot TOFU SSH / 1-liner):** Installs lightweight `nezia-agent` (`NodeRole.relay`, Go static binary, ~15 MB RAM, no Docker/DKMS), pulls declarative `DesiredState.relays[]` over mTLS `:8443`, reconciles `table ip nezia_relay` + D-47 hardening, and reports live `nft -j` byte/packet counters.
2. **Unmanaged / External Relay (Phase R1 MVP):** Generates a self-contained idempotent `nftables` + `systemd` 1-liner (including `--uninstall`) or registers an external `host:port` forward. Requires **zero public ports** on the Exit MP.

### 4. Client Config Delivery & Verified `amnezia-client 5.1.1.10` / `DefaultVPN` Wire Contract

- **Mode A (L4 Relay):** `VPNConfig.node_id` remains the Exit node; Exit `desired_state` is untouched. On `/sub/<token>` and in Web Panel `PeerDrawer`, routes (`Direct` / active relays) rewrite client artifacts on the fly without regenerating server peers. Admin VPN-first panel access (`https://10.200.1.1`) continues working seamlessly by pointing `nezia-admin.conf` `Endpoint` to the relay.
- **Verified `vpn://` Cascade contract (`amnezia-client@5.1.1.10` & `DefaultVPN`):**
  - Source inspection of `configKeys.h`, `awgProtocolConfig.cpp`, `connectionController.cpp`, and `localsocketcontroller.cpp` confirms two JSON string keys — `cascade_endpoint` and `cascade_port` (string) — stored in both `containers[0].awg` (`AwgServerConfig`) and `last_config` (`AwgClientConfig`), while `[Peer] Endpoint` inside `last_config.config` is rewritten to `<relay_host>:<relay_port>`.
  - `DefaultVPN` (`dfvpn.com`, `2.0.1+` supports AWG 3.1 on iOS) and `AmneziaVPN < 5.1.1.10` ignore `cascade_endpoint`/`cascade_port` and dial `last_config.hostName`/`port`.
  - Therefore Nezia supports two explicit modes in `nezia_core.vpn_conf.apply_relay_to_vpn_uri()`:
    - **`universal` (default):** sets `hostName`, `port`, and `.conf` `Endpoint` to the relay **and** populates `cascade_endpoint`/`cascade_port` — guaranteeing relay transit on **100% of clients** (`DefaultVPN`, `AmneziaVPN >= 5.1.1.10`, `AmneziaVPN < 5.1.1.10`, standalone `AmneziaWG`, `WireGuard`, routers).
    - **`cascade` (opt-in native `AmneziaVPN >= 5.1.1.10`):** preserves original Exit `hostName`/`port` while setting `cascade_endpoint`/`cascade_port` and `.conf` `Endpoint` to the relay.
- **Mode B (Smart Entry, Phase R3):** Entry uses its own server keypair (Exit private key is never copied). The wizard offers **Hybrid** (new peers default to Entry; existing stay on Exit) or **Grace-Period Migration** (provisions Entry peers and keeps Exit peers alive until first handshake / timeout), and auto-allows Entry's admin subnet in Exit Caddy ACL.

### 5. Five Technical Guardrails

1. **`nftables` `forward policy drop` compatibility (gap in Amnezia's reference script):** Amnezia's script adds `FORWARD` accept rules only for Docker (`iptables`) and UFW. On hardened `nftables` hosts (D-47 `chain forward { policy drop; }`), an `accept` in a separate table does not override a `drop` in `inet filter`. Both our D-47 `relay` profile and generated 1-liner script must explicitly allow `ct status dnat` + `ct state established,related` in the active `forward` filter chain.
2. **On-Demand mTLS `:8443` activation (Phase R2):** Day-1 standalone VDS keeps zero public TCP ports ([ADR-0009](0009-vds-onboarding-and-day1-access.md)). Internal ECDSA CA (`/etc/nezia/pki`) and Caddy `:8443` (`require_and_verify`) activate lazily only when adding the first Managed remote node, paired with an optional `nftables` source-IP allowlist of enrolled fleet nodes.
3. **N:M Data Model (`relay_forwards`):** Add `NodeRole.relay` and a dedicated `relay_forwards` table (`id`, `relay_node_id` nullable, `target_node_id`, `protocol` `udp|tcp`, `listen_host`, `listen_port`, `target_port`, `region`, `label`, `is_default`, `enabled`, `created_at`) so one Exit can have multiple relays and one relay can forward both AWG (UDP) and Xray (TCP) or multiple Exits.
4. **Universal + Native Cascade `vpn://` transformation:** Transform existing stored `vpn_uri` in-memory via `nezia_core.vpn_conf` without touching `VPNConfig.vpn_uri` in DB or regenerating server peers.
5. **Clean teardown:** Managed relays clear `table ip nezia_relay` declaratively when rules are removed; the manual script ships an `--uninstall` flag.

## Phased Delivery Plan (All Phases Scoped Here; Delivered Incrementally)

- **Phase R1 — L4 Relay MVP (starts now; no `nezia-agent` changes):**
  - `NodeRole.relay` + `relay_forwards` Alembic migration + CRUD API (`/relays/*`).
  - Hardened 1-liner `nftables` + `systemd` script generator (UDP + TCP, `forward` drop fix, Docker/UFW aware, `--uninstall`) + external `host:port` registration.
  - `apply_relay_to_vpn_uri()` (`universal` default + `cascade` 5.1.1.10 option), `.conf` / `vpn://` relay override, and `/sub/<token>` route switcher (+ `DefaultVPN` iOS hint).
  - Web Panel progressive-disclosure `RelaysCard` + `+ Add Relay` wizard on `ServerPage` and route selector in `PeerDrawer`.
- **Phase R2 — Managed L4 Relay (`nezia-agent` + On-Demand mTLS):**
  - Extend [ADR-0005](0005-node-agent-contract.md) with `DesiredState.relays[]` and `Report.relay_stats[]`.
  - Declarative `nftables` relay reconciler + D-47 `relay` profile in `nezia-agent`, on-demand PKI/Caddy `:8443` enablement, and live `Clients → Relay(s) → Exit` topology + byte counters in Web Panel.
- **Phase R3 — Day-2 Smart Entry Wizard:**
  - Package the production `entry-1` stack (`AWG 3.1 Mode A` + `SmartDNS` RU split + `awg-backbone`) as a reproducible `entry` bootstrap profile with Hybrid / Grace-Period Migration wizard and Exit Caddy ACL sync.

## Consequences

- **Positive:** Preserves 2-minute Day-1 single-VDS onboarding while giving operators a zero-migration Day-2 censorship bypass (Mode A) and a clean upgrade path to server-side RU split-routing (Mode B) without moving PostgreSQL or breaking `DefaultVPN` / legacy clients.
- **Trade-offs:** Without a shared DNS endpoint, switching an existing client from direct Exit to a newly added L4 Relay requires fetching the updated `.conf`/`vpn://` from `/sub/<token>` (or Web Panel) once per device; in exchange, Nezia retains zero external SPOFs and zero pre-tunnel DNS leaks.
