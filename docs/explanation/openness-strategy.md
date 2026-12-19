---
status: active
version: 1.0
type: strategy
context: open-source-and-modularization-strategy
tags: [strategy, open-source, licensing, modularization, open-core, subsystems]
last_audit: 2026-07-18
---

# Openness & Modularization Strategy

> Produced 2026-07-18 (Fable 5). Whether Nezia can become a self-standing OSS
> project without losing its Wormhole tie, which subsystems are worth extracting,
> and whether assembling a large project from open modules is sound in this
> domain. Companion to [ADR-0003](../adr/0003-roadmap-realignment.md).

## 1. Can Nezia live standalone without losing the Wormhole tie? — Yes

ADR-0003 already did the load-bearing work: the Nezia↔Wormhole tie is reduced to
**three versioned contracts** (desired-state, node-agent API, AGW) plus a
governance rule "no Wormhole specifics in the open core." Wormhole is Nezia's
**anchor customer**, not its owner: as long as it consumes Nezia through the same
contracts as any third party, the tie is formalized and cannot be "lost," and
Nezia cannot be broken by decisions about Wormhole's openness — they are on
opposite sides of the seam.

The niche is real: the Amnezia ecosystem (the de-facto self-hosting standard in
the RU-speaking world in 2026) has **no multi-node orchestrator**. Marzban /
Remnawave cover Xray panels, wg-easy covers single WG — but "Portainer for a
fleet of Amnezia nodes" is empty space. Nezia + a Go agent targets exactly that.

### What it takes (honest list)

- **(a) License mechanics conflict with the current plugin plan.** Open Core with
  a *private* paid plugin is incompatible with an AGPL core if the plugin is an
  in-process Python import — the plugin becomes a derivative work you must open.
  Two options: an Apache/MIT core (plugins free, but so are competitor forks), or
  an **AGPL core + a process/network plugin boundary**. Decide before N4 and
  before the first external star. Recommendation for "more open-source" +
  durability: **AGPL-3.0 core** — it defends against the only real threat to an
  OSS panel (someone running Nezia-as-a-Service and returning nothing) and forces
  the correct plugin architecture. See [ADR-0002](../adr/0002-core-license-and-plugin-boundary.md).
- **(b) Secure-by-default becomes an ethical, not a technical, item.** Audit A4
  (open-until-set, default `nezia_pass`) in a self-hosted anti-censorship product
  is a responsibility: the install base is precisely the people a state hunts.
  Plus signed releases (audit E3) — users of anti-censorship tools are the classic
  target for trojanized builds.
- **(c) Realistic community expectations.** Most OSS projects never get a second
  maintainer. Plan for years 1–2 of openness to buy transparency, trust,
  adoption, and bug reports — not hands. The AI-native doc discipline already in
  place (Diátaxis, ADR, session_state) is exactly what lowers the entry barrier
  for an external developer *and their agent*.
- **(d) "Two masters" of the roadmap.** Until 1.0, optimizing for Wormhole's MVP
  is right. After going public a second customer appears — the community. The
  three contracts are the defense: whatever the community asks either fits the
  generic core or is a module. Rule: **Wormhole gets no private Nezia branches —
  only modules over the contracts, like everyone.**

## 2. Subsystems worth extracting as separate repos

| Subsystem | What it is | Audience | Secrecy cost of opening |
| :-- | :-- | :-- | :-- |
| **Go node-agent** (N2) | Pull-only agent: provision empty VDS → harden to a profile → deploy containers → desired-state over mTLS, zero inbound ports, blast-radius = node | Anyone managing 2–20 VDS without Kubernetes; homelabs, small hosters | **Low** — generic by construction (ADR-0003 requires it) |
| **Protocol Viability Matrix harness** | Live test rig: transports (AWG-2.0 / Reality / SS-2022 / Hysteria2) vs TSPU, active probing, delayed blocking | The whole anti-censorship community (net4people, transport authors, researchers) | **Low**; value huge — see below |
| **AGW server** (open `v1/config` impl) | Own gateway vs `gw.amnezia.org`: envelope, `expires_at` rotation, white-label | Everyone rebuilding the Amnezia client for themselves | **Zero** — the contract is already public (GPLv3 client) |
| **Fortress profile** (hardening) | Reproducible profile: Ruroco SPA → dynamic nftables, XDP, Landlock, systemd-creds, watchdog | Anyone hosting in a hostile environment; overlaps the project's own provision-plan/ruroco-guide | **Low** — techniques are public; value is in the vetted assembly |
| **Routing Engine** (data-plane brain) | Selective routing: nftables sets + ip rule + PBR, fail-closed | Large RU self-hosting audience (kvas/zapret/sing-box ecosystem) | **Medium** — Wormhole's crown jewel, but the technique is public knowledge |

Three emphases:

- **The agent may be a more valuable OSS asset than Nezia itself.** "A light,
  secure, pull-only agent for a small fleet without K8s" is a pain far wider than
  VPN. Opening it separately draws an audience and contributors a panel never
  will, and Wormhole gets its most security-critical component hardened by outside
  eyes.
- **The viability matrix is the most underrated candidate.** A reproducible,
  periodically-run rig of "what actually crosses TSPU today" is a *research
  contribution*, not just a utility — the community has no open tool for it. The
  code reveals the *method*, not your nodes; opening methodology + aggregate data
  while keeping specific vantage points private is pure upside.
- **Fortress and Routing Engine can open as "reference + technique docs"** without
  the live config. The technique (nftables/XDP/Ruroco) is public; the value is
  the vetted, reproducible assembly. An open Fortress profile even builds trust:
  in a hostile domain a user trusts an inspectable defense more.

## 3. Is assembling Wormhole from open modules sound? — Yes, and it dominates

The usual OSS-vs-monetization dilemma is reframed in the **anti-censorship**
domain by a third axis: **trust and survivability.**

- **Code secrecy protects almost nothing.** The adversary is not a competitor
  reading the repo but a state with DPI, which detects you by *traffic and
  on-wire behavior*, not source. Kerckhoffs in the pure: strength lives in keys
  and operational diversity (protocol agility), not in a secret mechanism.
- **Code secrecy actively harms trust.** A user of an anti-censorship tool risks
  their freedom. "Trust my closed binary" is what the authorities also demand.
  Openness is a *functional product requirement*: auditability is part of the
  value proposition (why Signal, Tor, Amnezia are open — it is a condition of
  existence, not charity).
- **Openness is survivability.** A closed project dies with its author /
  jurisdiction. Open modules are forked, mirrored, and outlive the blocking of a
  single maintainer.

### The one boundary that matters

Open **everything that is a mechanism**; keep private **everything that is a
current operation**:

| Open (mechanism) | Private (operation) |
| :-- | :-- |
| Node-agent, AGW server, Fortress profile, Routing Engine (as reference), matrix harness, Nezia core | Live node registry & addresses; current vantage points; keys; current Reality SNI / fronting domains; live configs; economy/billing as a plugin |

This split is already in the docs (MP-N2: a node learns only its own state, not
the fleet map; off-fleet MP; per-node secrets). The architecture where opening
code does not expose operation **is already designed**. That is the answer to the
"commerce vs resisting the state" dilemma: they do not conflict when the boundary
runs along "code open / deployment private," not "project open / project closed."

### Honest costs and risks

- **Integration tax is real.** Three versioned contracts = forever discipline:
  every breaking change coordinated across repos, semver honored, contract tests
  on the seams. The engineering culture for it exists; the work is continuous.
- **"Modularity from nowhere" risk.** Never open a subsystem without a clean
  boundary — you get either Wormhole leakage into a "generic" module or a dead
  repo. Rule: **open a module only when its contract is stable and it runs
  standalone.** Agent = yes (boundary set by ADR). Economy = only after N4.
  Routing Engine = only after it is lifted out of the node.
- **Opening ≠ community** (see 1c). Four repos = four issue trackers, release
  cycles, security inboxes. One loved repo (agent or matrix) beats five
  abandoned ones.
- **Contributor threat model.** In anti-censorship OSS a public RU contributor may
  be at risk. This constrains process (anonymous PRs, no real-name CLA, care about
  whose nodes get "outed" in tests) — part of the maintainer's responsibility.

## 4. Conclusion

Open modular assembly is **strategically stronger than a closed monolith** for
this domain, subject to the "mechanism open / operation private" boundary. The
argument is engineering-pragmatic, not ideological: openness buys trust
(a product condition), survivability (a mission condition), and adoption (Nezia's
condition for standalone growth) — and with correct seam architecture **gives the
adversary nothing it would not get anyway**, without blocking monetization (which
moves into a private plugin and private operation, not code secrecy).

The one decision not to defer: the core license and the physical plugin boundary
(§1a → ADR-0002). Everything else — agent, matrix, AGW, Fortress — opens
incrementally as contracts stabilize; each step is reversible toward *more*
openness and near-irreversible toward closing. So starting with the safest and
most community-valuable pieces — the **node-agent and the viability matrix** — is
the optimal first move, serving Wormhole and the owner's OSS conviction at once.

## Links

- Alignment + action plan: [ADR-0003](../adr/0003-roadmap-realignment.md) & [roadmap.md](../roadmap.md)
- License decision: [ADR-0002](../adr/0002-core-license-and-plugin-boundary.md)
- Unified Nezia 2.0 platform: [ADR-0011](../adr/0011-nezia-v2-unified-go-svelte-sqlite.md)
