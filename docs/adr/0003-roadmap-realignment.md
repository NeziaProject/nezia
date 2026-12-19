---
status: accepted
version: 1.1
type: adr
context: adr
tags: [adr, roadmap, wormhole, management-plane, strategy, sequencing]
last_audit: 2026-07-18
---

# 0003 — Roadmap realignment: adopt the N0–N4 evolution path

**Status:** Accepted (2026-07-18). See [roadmap.md](../roadmap.md) and
[ADR-0011](0011-nezia-v2-unified-go-svelte-sqlite.md) for current evolution.

## Context

Two development plans for Nezia currently coexist and **conflict**:

- **Nezia's own roadmap** ([../roadmap.md](../roadmap.md) 6.3 → 6.5): gamification
  → core economy + referrals → Telegram Stars + plugins → Web panel.
- **Wormhole ADR-0003** (accepted 2026-07-07) + the readiness map: evolve Nezia
  into a generic Management + Control plane via **N0 (hygiene) → N1 (de-single-
  host) → N2 (Go node-agent) → N3 (AGW gateway + de-Telegram identity) → N4
  (economy → private plugin)**.

These are opposing courses. 6.3 embeds economy deeper into the open core while N4
extracts it; 6.3–6.4 build on `telegram_id`-as-identity while MP-D1 requires
`installation_uuid` + `api_key`. The `telegram_id` PK is referenced by 5 model
FKs across 13 API files — already the track's most expensive refactor; 6.3 makes
it dearer. A hand-off from the Wormhole track (2026-07-07) was never integrated
into Nezia's own state — organizational drift.

The July 2026 architecture audit (archived on `v1-legacy`)
independently arrived at the same core conclusions (findings A1/A2/A3/A8 = the
control/data-plane split), and confirmed that sessions 8–13 already completed the
**N0** phase. Nezia sits on the N0 → N1 boundary.

## Decision (proposed)

1. **Adopt the N0–N4 evolution path** from Wormhole ADR-0003 as Nezia's primary
   sequence. Treat the Wormhole `management-plane` spec
   (`mp-requirements.md`, `nezia-readiness.md`) as the upstream target contract.
2. **Freeze roadmap stages 6.3–6.5** (gamification, economy, referrals, Stars,
   Web) behind N4. No new economy code lands in the open core before the plugin
   boundary ([ADR-0002](0002-core-license-and-plugin-boundary.md)) exists.
3. **Record the readiness §5 answers** (in the alignment doc) as the confirmed
   audit input, superseding the stale `nezia-readiness.md` facts.
4. **Governance:** Wormhole consumes Nezia only through the three versioned
   contracts (desired-state, node-agent API, AGW) — no Wormhole-specific code in
   Nezia's open core, no private Nezia branches for Wormhole.

## Consequences

- **+** The two repos read one plan; the critical-path `telegram_id` refactor is
  done before it is made more expensive by economy features.
- **+** Nezia becomes a more valuable standalone OSS product; Wormhole gets its
  Management Plane over a clean seam.
- **+** July's N0 work is validated as necessary groundwork, not a detour.
- **−** The visible product roadmap (gamification/economy) is deferred — no new
  user-facing features until the core is node-ready. A deliberate trade of
  short-term features for durable architecture (matches Wormhole's "budget/time
  not critical, favor correct evolution").
- **−** Ongoing contract discipline across two repos (semver, contract tests).
- **Follow-up:** update [../roadmap.md](../roadmap.md) to mark 6.3–6.5 as frozen-
  behind-N4 once accepted; keep the economy as plugin-only work items.
