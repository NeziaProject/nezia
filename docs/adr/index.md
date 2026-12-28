---
status: active
version: 1.0
type: adr
context: adr-register
tags: [adr, decisions, architecture]
last_audit: 2026-11-25
---

# Architecture Decision Records

This directory is the register of Nezia's architecture decisions. Add each new
decision as its own file named `NNNN-kebab-title.md` (e.g. `0001-uv-workspace.md`)
using the [ADR](https://adr.github.io/) format: **Context → Decision →
Consequences**.

## Foundational decisions (fleet-alignment initiative)

The foundational v1 decisions below are preserved for historical reference
(superseded for Nezia 2.0 by [ADR-0011](0011-nezia-v2-unified-go-svelte-sqlite.md)).

| # | Decision |
| :-- | :-- |
| 1 | Python 3.13 (stable; not free-threaded 3.14t). |
| 2 | Full uv-workspace with **named** `src/` packages (`nezia_api`, `nezia_bot`, `nezia_core`). |
| 3 | Dependency versions resolved by the uv resolver (floors → `uv lock --upgrade`). |
| 4 | Release engine = python-semantic-release (PSR), not commitizen. |
| 5 | Independent per-component versioning (`api-v*` / `bot-v*` / `core-v*`). |
| 6 | Default branch `main`, aligned with the fleet reference projects. |
| 7 | SOPS + age for secrets; the private key never lives in the repo. |
| 8 | ~~Out of scope (separate P3 track): API auth (JWT/API-key), splitting files > 250 lines.~~ **Superseded:** 250-line modularity complete; API auth addressed by [ADR-0001](0001-api-service-token.md) (service token) and [ADR-0008](0008-web-admin-panel-and-auth.md) (browser admin auth). |
| 9 | Version lives **only** in git tags; CI stamps it as `APP_VERSION`, read via `nezia_core.get_version()`. |

## New decisions

| # | Decision |
| :-- | :-- |
| [0001](0001-api-service-token.md) | Shared service token (`X-Service-Token`) gates the internal API; open-until-set, `Authorization` reserved for future user JWT. |
| [0002](0002-core-license-and-plugin-boundary.md) | **Accepted** — AGPL-3.0 core + an out-of-process plugin boundary (Option A); blocks N4. |
| [0003](0003-roadmap-realignment.md) | **Accepted** — adopt the N0–N4 evolution path (Wormhole ADR-0003); freeze roadmap 6.3–6.5 behind N4. |
| [0004](0004-repository-topology.md) | **Accepted** — keep the Python MP core as a monorepo; spin out only modules crossing a language/license/visibility boundary (Go agent, economy plugin, matrix). |
| [0005](0005-node-agent-contract.md) | **Accepted** — pull-only desired-state node-agent contract (HTTP/JSON over mTLS overlay); uniform (no local-socket path); the acceptance spec for the N2 Go agent + N1.2. |
| [0006](0006-onboarding-and-administration-model.md) | **Accepted** — client apps consume configs only (no SSH admin); two onboarding tiers (self-hosted `nezia-agent bootstrap` / future hosted SaaS) over one bootstrap module; SSH = one-shot use-and-discard; SaaS seams reserved (`Node.owner_id`, tenant-agnostic bootstrap, billing behind the ADR-0002 plugin boundary). |
| [0007](0007-container-images-and-xray-protocol-strategy.md) | **Accepted** — Nezia owns its container images for greenfield (`nezia-xray`/`nezia-awg`), dropping the Amnezia-image dependency; one multi-protocol Xray image (VMess/VLESS/Trojan/SS — per-protocol logic lives in the reconcile client-model, not new images); different *engine* (Hysteria2/TUIC) = separate image or sing-box; AWG keeps the AmneziaWG protocol, swaps only the image; adoption stays image-agnostic (basis of the "lite" edition; full = fleet + own-image provisioning + billing). |
| [0008](0008-web-admin-panel-and-auth.md) | **Accepted** — Single-node-first Open-Core Web Admin Panel (progressive multi-node disclosure), lightweight static SPA in root `web/` (`React 19 + Vite + Tailwind v4 + TanStack Query + wouter + Biome + pnpm`, `web-v*`), `BI-014` Variant A (Obsidian & Gold Telemetry), browser auth contour (`HttpOnly` cookie + CSRF, `Argon2id` + Bot OTP), Zero-Exposure Caddy deploy (`10.200.1.1`). Partially supersedes ADR-0003 for Admin UI. |
| [0009](0009-vds-onboarding-and-day1-access.md) | **Accepted** — End-to-end VDS onboarding pipeline & Day-1 access boundaries: VPN-first Zero-Exposure default (`https://<vpn-gw>`) + opt-in `--domain` + emergency `ssh -L`; Docker Compose all-in-one default (native `systemd` supported); one-time `/setup` token + strictly optional Telegram bot; one-shot local `nezia-helper`, `cloud-init`, and `/sub/<token>` client delivery instead of building a custom VPN client (explicit v1.x non-goal); future `*.nodes.nezia.dev` DNS-01 TLS. |
| [0010](0010-day2-relay-and-smart-entry.md) | **Accepted** — Exit-First Day-1 onboarding + optional Day-2 Transit wizard on the Server screen (`RU` / `Non-RU`, Mode A lightweight L4 `nftables` Relay via Unmanaged 1-liner or Managed `nezia-agent`, Mode B L3 Smart Entry with SmartDNS RU-split; MP always stays on foreign Exit; no shared tech-domain SPOF; `universal` + `amnezia-client 5.1.1.10` native `cascade_endpoint`/`cascade_port` support compatible with `DefaultVPN`; phased delivery R1→R2→R3). |
| [0011](0011-nezia-v2-unified-go-svelte-sqlite.md) | **Accepted** — **Nezia 2.0**: unified Go `1.27` + SQLite (WAL) + Svelte 5 Progressive PWA + built-in Go Telegram Bot (`github.com/go-telegram/bot`) + built-in TLS/ACME/mTLS monorepo under single `AGPL-3.0-only` license; privilege-separated `nezia serve` (unprivileged) ↔ `nezia agent` (pull-only `/agent/v1`); 3-tier dataplane (`Kernel DKMS` → `Userspace amneziawg-go` → `Docker Nezia Lite` with `Safe-Merge` & `D-47 docker-safe`); `Amnis` router integration & GitHub-native CI/CD. |
| [0012](0012-declarative-smart-entry-and-multi-exit.md) | **Accepted** — **Fleet Resilience & Declarative Smart Entry (`v1.11.0`)**: declarative Fleet mTLS (`:8443`), per-interface Stealth Source-IP ACLs (`PortACLs`), Zero-SSH fail-closed Control Plane migration (`promote-cp` + `rebind-cp`), Zero-Trust On-Host Keygen Multi-Exit Backbone (`table 100` + `blackhole` kill-switch + hysteresis watchdog), and embedded zero-dependency Native Go DNS Engine (`:5353` DoH/DoT + `SO_MARK=0x10` + Amnis ULM 2.0 `RadixEngine` + non-destructive `table inet brain`). |
| [0013](0013-v112-declarative-dx-and-mcp.md) | **Accepted** — **Declarative Deployment DX, Human/Agent Parity & Built-in MCP (`v1.12.0`)**: context-aware remote thin CLI (`nezia login`), unified 6-stage zero-SSH fleet diagnostics (`nezia doctor --fleet` + WebUI Healthcheck), one-step inter-node links (`POST /api/v1/fleet/links` + `nezia fleet link`), pure-Go declarative scenario blueprints (`nezia plan`/`apply` + 3-step WebUI wizard), zero-dependency stdio MCP server (`nezia mcp`, read-only by default), and atomic `bootstrap`/`promote-cp` ergonomics. |
