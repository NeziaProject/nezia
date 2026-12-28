---
status: accepted
date: 2026-12-28
title: ADR-0013 — Nezia v1.12 Declarative Deployment DX, Human/Agent Parity & Built-in MCP
---

# ADR-0013 — Declarative Deployment DX, Human/Agent Parity & Built-in MCP (`v1.12`)

## Context

By `v1.11.2`, Nezia's dataplane runtime (AWG 3.1+ Mode A, Fleet mTLS, Stealth ACL, Multi-Exit `table 100` failover, Native Go Smart Entry, hot-synced `routed_cidrs`, and inter-tunnel isolation) is production-hardened. However, provisioning multi-node topologies still required chaining dozens of imperative SSH/API steps across nodes, inspecting state over SSH, and manually extracting `NEZIA_SERVICE_TOKEN` for remote scripts or AI agents.

## Decision

Introduce a unified **Human/Agent Parity** layer built on pure domain engines (`internal/core/fleet`, `internal/core/blueprint`) exposed identically through REST `/api/v1/*`, Svelte 5 WebUI wizards, a remote thin CLI (`nezia login`), and a zero-dependency stdio MCP server (`nezia mcp`):

1. **Remote Thin CLI (`nezia login` / `logout` / `context`, `fleet`, `peer`, `smart-entry probe`):**
   - Persists operator API context (`0600`) in `~/.config/nezia/context.yaml` (with automatic fallback to `/etc/nezia/serve.env` on the Control Plane host).
   - Eliminates SSH-based `curl` recipes while preserving full audit logging and `X-Service-Token` authentication.
2. **Unified 6-Stage Fleet Diagnostics (`GET /api/v1/fleet/doctor`, `nezia doctor --fleet`, `FleetHealthModal`):**
   - Evaluates heartbeat/version, firewall isolation, tunnel liveness & `routed_cidrs` drift (`TX > 0, RX == 0`), Multi-Exit failover/RTT, Mode B Smart Entry DNS/`@vpn_dst`, and D-47 host baseline without SSH.
   - Returns deterministic PASS/WARN/FAIL status codes (`--strict` fails on warnings).
3. **One-Step Inter-Node Link (`POST /api/v1/fleet/links`, `nezia fleet link`, `NodeUplinksCard`):**
   - Links `from_node -> to_node` (`primary-exit`, `backup-exit`, or `mesh`), optionally auto-provisioning an isolated `infra` interface (`DTLS`/`QUIC` + Stealth ACL) when the target only exposes client VPN networks, while keeping Zero-Trust on-host keygen intact.
4. **Declarative Scenario Blueprints (`internal/core/blueprint`, `POST /api/v1/fleet/blueprints/{plan,apply}`, `nezia plan/apply`, `ScenarioWizardModal`):**
   - Pure-Go YAML/JSON parser (`go.yaml.in/yaml/v3`) with 3 canonical presets (`home-gateway`, `roam-lan-mesh`, `ru-entry-smart`), non-destructive `Plan()` diff previews, and idempotent `Apply()`.
5. **Built-in Zero-Dependency Stdio MCP Server (`nezia mcp`):**
   - Standard JSON-RPC 2.0 MCP over stdio (`initialize`, `ping`, `tools/list`, `tools/call`) running strictly **read-only by default**; mutating tools require explicit `--allow-write`.
6. **Atomic `bootstrap` & `promote-cp` Ergonomics:**
   - Added `--ssh-port` and `--stealth-acl` to `nezia bootstrap --harden`, `-mtls-addr auto` + automatic `NEZIA_SERVICE_TOKEN` initialization in `promote-cp`, and 1-click **"Use This CP & Select All"** in `SettingsRebindCP`.

## Consequences

- **Positive:** Humans and AI agents share the exact same tested domain logic, audit trail, and deterministic JSON contracts; multi-node rollouts drop from ~25 imperative commands to 1–3 declarative operations.
- **Guardrails:** `internal/core/blueprint` respects strict Clean Architecture DIP; `nezia mcp` never exposes private keys, `master.key`, or raw session cookies and blocks writes unless `--allow-write` is explicitly enabled.
