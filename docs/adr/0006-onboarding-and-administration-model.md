---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, onboarding, bootstrap, administration, saas, tiers, node-agent]
last_audit: 2026-07-19
---

# 0006 — Onboarding & administration model

**Status:** Accepted (2026-07-19). Builds on [ADR-0005](0005-node-agent-contract.md)
(pull-only node-agent contract) and [ADR-0002](0002-core-license-and-plugin-boundary.md)
(economy = out-of-process plugin). Product-level decision: who administers nodes,
how a node (and the first MP) comes into existence, and which seams are reserved
for a future hosted (SaaS) offering.

## Context

The standalone target user has **exactly one rented VDS** — no homelab, no fleet.
The Amnezia ecosystem's UX bar is "enter SSH credentials into an app, get a
working VPN server". Amnezia-family clients (AmneziaVPN, AmneziaWG, DefaultVPN,
and compatible) can also *administer* servers over SSH, storing root credentials
on the phone. Nezia's architecture is declarative: the agent continuously
reconciles a node to MP-issued desired-state (ADR-0005), which is fundamentally
incompatible with a second, imperative administrator on the same host.
"SSH in and run a bash script" is too high an entry barrier for the target user.

## Decision

### 1. Client apps are config consumers ONLY — never administrators

Amnezia-family / compatible clients receive `vpn://` URIs and `.conf` profiles
(their import path — full compatibility kept). They never hold SSH credentials
to Nezia-managed nodes. Rationale: (a) **two-masters conflict** — any SSH-side
change is drift the agent must revert; (b) **security** — SSH root credentials
on a phone defeat the pull-only / zero-inbound-ports / blast-radius model that
this audience specifically needs. Administration happens exclusively through
Nezia's own surfaces: bot, web-dash (planned), bootstrap tooling.

*Migration niche (later, post agent CP5):* **adoption** — the agent's first
reconcile can adopt pre-existing Amnezia containers on a server previously set
up by an Amnezia app. A one-way import, not a coexistence mode. Adoption is
**image-agnostic** (opaque `server_config` + edit-in-place reconcile), so it
does not matter whose image runs the container — this is the basis of the
"lite" edition in
[ADR-0007](0007-container-images-and-xray-protocol-strategy.md). The importer
MUST load the server's existing clients into the MP DB **before the first
reconcile**, or reconcile prunes the clients it does not yet know.

### 2. Two onboarding tiers, one bootstrap mechanism

- **Tier 1 — self-hosted (the OSS product).** The first MP is the only place a
  terminal is unavoidable, minimized to **one command**: `nezia-agent bootstrap`
  (a mode of the same Go binary) interactively deploys the all-in-one stack
  (MP + agent + VPN containers) on the user's single VDS. `NodeRole.standalone`
  models this; the ADR-0005 contract holds unchanged over localhost ("MP
  off-fleet" is a Wormhole-deployment mandate, not a product constraint).
  **After bootstrap, the terminal is never needed again**: additional nodes are
  added via bot/web by entering IP + SSH credentials; the MP performs a
  **one-shot** SSH bootstrap (install agent + enrolment token) and the node
  lives by the pull contract from then on.
- **Tier 0 — hosted (future SaaS).** A multi-tenant MP + bot operated by us;
  the user never sees a terminal: they message the bot, provide one-shot SSH
  credentials for their rented VDS (Amnezia-style UX), the MP deploys the
  agent. "Rent a node from us" later replaces the SSH step entirely — the same
  flow with a different entry point. Tier 0 reuses the exact bootstrap module
  Tier 1 uses for "add a second node" — built once.

### 3. SSH is a one-shot bootstrap channel, never a control channel

MP-side SSH credentials are **use-and-discard**: used for the single bootstrap
session, never persisted, action audit-logged. All ongoing control flows through
the ADR-0005 pull contract. (Recovery re-bootstrap = the user re-enters
credentials.)

### 4. SaaS-readiness seams (lay in now; build after OSS adoption)

Only decisions that are expensive to retrofit are reserved now; SaaS itself is
**not** designed until the OSS product works and has users (OSS adoption is the
SaaS funnel):

- **`Node.owner_id`** (tenant ownership) — reserved as a future additive
  migration; no code now.
- **Identity is not Telegram-bound** — already planned as N1.3
  (`installation_uuid` + `api_key`); doubles as the web-dash prerequisite.
- **Bootstrap module is tenant-agnostic** — "deploy agent on host X with token
  Y" must not assume a single global admin (no `ADMIN_ID` assumptions).
- **Billing stays behind the plugin boundary** (ADR-0002) — SaaS monetization
  lands as a private out-of-process plugin, core stays open.

## Consequences

- **+** One administrative source of truth (desired-state); no drift wars; no
  root credentials on client devices.
- **+** Amnezia-level onboarding UX is reachable without weakening the security
  model: one command for self-hosters, zero-terminal for hosted users.
- **+** The hosted business grows out of the same bootstrap module — no parallel
  infrastructure.
- **−** A new deliverable block appears (post agent CP6, pre/with web-dash):
  `bootstrap` mode of the agent binary, MP-side SSH bootstrap module, all-in-one
  compose profile — recorded in the roadmap as the **onboarding block**.
- **−** Users coming from Amnezia apps must switch administration habits; the
  adoption importer is the migration bridge.

## Links

- [ADR-0005 node-agent contract](0005-node-agent-contract.md) ·
  [ADR-0002 license/plugin boundary](0002-core-license-and-plugin-boundary.md)
- [explanation/openness-strategy.md](../explanation/openness-strategy.md) (standalone
  product, anchor-customer rule)
