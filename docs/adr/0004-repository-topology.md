---
status: accepted
version: 1.1
type: adr
context: adr
tags: [adr, monorepo, repository, topology, modularization, open-source]
last_audit: 2026-07-18
---

# 0004 — Repository topology: monorepo core + spun-out modules

**Status:** Accepted (2026-07-18). Depends on
[ADR-0002](0002-core-license-and-plugin-boundary.md) (license/plugin boundary,
Option A) and [ADR-0003](0003-roadmap-realignment.md) (N0–N4 path). Rationale in
[../explanation/openness-strategy.md](../explanation/openness-strategy.md).

## Context

The accepted submodule-split concept (Wormhole ADR-0003: three versioned coupling
contracts) raises a repository question: should Nezia stay a monorepo of services,
or split per service, as the modules multiply (Go agent, AGW server, economy
plugin, viability matrix)?

The confusion to resolve: **"self-sufficient submodule" is a *contract* boundary,
not automatically a *repository* boundary.** A repo split is justified only when a
contract boundary **also** crosses a boundary of language, license, audience, or
visibility. "Split into submodules" must not be read as "explode the monorepo per
service" — Nezia is already microservices (`api` + `bot` as separate deployables)
inside one repo, which is correct: a service boundary ≠ a repo boundary.

The decision axes (monorepo when the answer is "same/coupled", split when "different"):

| Axis | api / bot / core |
| :-- | :-- |
| Frequency of atomic cross-cutting change | High (schema change in `nezia_core` → both services in one commit) |
| Shared language / toolchain | Same (all Python, one `uv` workspace) |
| Coupled release cadence | Coupled (a core change forces both rebuilds) |
| Same audience / visibility | Same |
| License boundary | Same |

`api`/`bot`/`core` score monorepo on **every** axis, and per-component PSR
(`api-v*`/`bot-v*`/`core-v*`) + path-gated builds already give independent
versioning without independent repos.

## Decision (proposed)

**Keep the Python Management-Plane core as a monorepo; spin out only modules that
cross a language, license, or visibility boundary.**

| Module | Repo | Forcing axis |
| :-- | :-- | :-- |
| `nezia-core` + `api` + `bot` | **Monorepo (this repo), AGPL** | none crossed — all axes favour monorepo |
| **AGW server** | **In the monorepo** (`services/agw`) | Python, same cadence/team/license — a contract-only boundary (MP-C3) |
| **Go node-agent** | **Separate repo**, public, permissive (Apache/MIT) | language + audience + visibility + cadence (MP-C2) |
| **Economy plugin** | **Separate repo**, private, own license | **license** — an AGPL core cannot legally contain a private in-repo plugin (ADR-0002) |
| **Viability matrix harness** | **Separate repo**, public, research-friendly | audience (whole anti-censorship community); Wormhole-side |
| **Fortress / Routing Engine** | Wormhole-side, not Nezia | governance rule — no Wormhole specifics in Nezia's open core |

The two **hard** triggers are license (a private plugin *must* be a separate repo
under AGPL) and visibility (opening a module opens the whole repo — an AGPL core +
private plugin + public agent are three regimes that cannot share one repo). AGW
is the illustrative counter-case: a contract boundary (MP-C3) that **stays in the
monorepo** because no other axis is crossed.

**Trigger for each spin-out: contract stability, not the calendar.** A module
leaves the monorepo only when its contract is stable AND it runs standalone. Until
then it lives in-repo. First spin-out: the Go node-agent, at N2.

## Consequences

- **+** No cross-repo version dance for the tightly-coupled Python core; atomic
  schema changes stay one commit.
- **+** Each spun-out module gets its own license/visibility/audience regime —
  which is exactly what enables the OSS strategy (open the agent, keep the plugin
  private) without contaminating the core.
- **+** Avoids the distributed-monolith anti-pattern at solo-maintainer scale
  (network + version boundaries where a function call sufficed).
- **−** The monorepo couples *deployment*: one `deploy.yml` ships api+bot to one
  VDS. As N1/N2 fragment the topology (agent on nodes, MP on home infra), the
  pipeline — not the repo — must decompose. Watch this at N1.
- **−** Each spun-out repo is real overhead (issues, releases, security inbox,
  contract-version coordination). Do not over-split: `api`↔`bot` must **not** be
  separated. Extract only the agent, matrix, and (by law) the economy plugin.
- **Follow-up:** when N2 starts, create `nezia-agent` repo-ready from the first
  commit; when N4 starts, the economy plugin is born in its own private repo.
