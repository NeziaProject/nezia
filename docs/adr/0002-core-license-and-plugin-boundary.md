---
status: accepted
version: 1.1
type: adr
context: adr
tags: [adr, license, open-source, open-core, plugin, governance]
last_audit: 2026-07-18
---

# 0002 — Core license & plugin boundary

**Status:** Accepted (2026-07-18) — **Option A chosen** (AGPL-3.0 core +
out-of-process plugin boundary); the private-plugin goal is confirmed. Blocks N4
(economy → private plugin). Rationale in
[../explanation/openness-strategy.md](../explanation/openness-strategy.md).

## Context

Nezia is planned to become a self-standing open-source multi-node Amnezia
orchestrator, with the financial logic (balance, transactions, referrals,
Telegram Stars) kept as a **private Open-Core plugin** (Wormhole ADR-0003, N4).
Two things must be decided together, because they constrain each other:

1. **The core license.**
2. **The physical plugin boundary** — how a private plugin attaches without its
   license status contaminating (or being contaminated by) the core.

The conflict: Open Core with a *private* paid plugin is **incompatible** with an
AGPL/GPL core if the plugin is an in-process Python import — under copyleft the
plugin becomes a derivative work that must be released. The boundary choice
therefore is not cosmetic; it decides whether a private plugin is even legal.

The owner's stated conviction is "more open-source," alongside real commercial
and anti-authoritarian-resistance considerations (an install base of users in
hostile jurisdictions).

## Decision

**Chosen: Option A — AGPL-3.0 core + a process/network plugin boundary.** The
owner confirmed the private-plugin goal and long-term stewardship, which is what
this option is optimized for. Options B and C (below) were considered and
rejected.

- **Core license: AGPL-3.0.** Defends against the only real threat to an OSS
  panel — someone running Nezia-as-a-Service and returning nothing — by requiring
  network-served modifications to be published. For an anti-censorship tool,
  auditability is also a product requirement, not charity (cf. Signal, Tor,
  Amnezia).
- **Plugin boundary = out-of-process.** Plugins attach over a stable local API
  (a separate process / network seam), **never** as an in-process import of core
  modules. This keeps a private plugin legally separable from the AGPL core AND
  forces the clean modular architecture the project needs anyway (it dovetails
  with the three Wormhole coupling contracts and with removing the static-mixin
  service layer, audit A6).

### Considered alternatives

- **Option B — Apache-2.0 / MIT core.** Maximally permissive; plugins (including
  private ones) attach freely, in-process is fine. **But** competitor forks and
  closed SaaS rehosting are equally free — weaker protection for a project the
  owner intends to nurture long-term. In-process plugins also let the "economy in
  the open core" anti-pattern creep back.
- **Option C — AGPL core + in-process plugin.** Legally forces the plugin open —
  i.e. **no private plugin is possible**. Only viable if the economy is meant to
  be open too. Rejected unless the owner drops the private-plugin goal.

## Consequences

- **+ (A)** Strong anti-rehosting protection; a legal private plugin; and the
  boundary discipline improves the core architecture (DI, typed contracts).
- **+ (A)** Aligns with MP-N contracts — the plugin seam is just one more
  versioned API.
- **− (A)** Out-of-process plugins cost some latency and an IPC/serialization
  layer; the economy plugin must be designed against the seam from day one (N4),
  not bolted on.
- **− (A)** AGPL deters some corporate adopters (a feature here, not a bug).
- **Resolved (2026-07-18):** the owner confirmed the private-plugin goal +
  long-term stewardship, so Option A stands. Options B (permissive reach over
  anti-rehosting) and C (open economy, in-process plugin) are rejected.

## Follow-ups

- Add the AGPL-3.0 `LICENSE` file to the repo root and an SPDX header policy
  before the first public star (tracked, not done here).
- The economy plugin (N4) must be designed against an out-of-process seam from
  its first commit and born in its own private repo (see
  [ADR-0004](0004-repository-topology.md)).
