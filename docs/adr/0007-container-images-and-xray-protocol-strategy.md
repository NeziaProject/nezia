---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, container-images, xray, vmess, amneziawg, adoption, editions, observability]
last_audit: 2026-07-22
---

# 0007 — Container image sourcing & Xray protocol strategy

**Status:** Accepted (2026-07-22). Builds on [ADR-0005](0005-node-agent-contract.md)
(opaque `server_config` in desired-state), [ADR-0006](0006-onboarding-and-administration-model.md)
(adoption; client apps are config consumers, not administrators) and
[ADR-0002](0002-core-license-and-plugin-boundary.md) (open core + plugin
boundary). Decides whether Nezia keeps shipping Amnezia's container images, how
many images the Xray protocol family needs, and how this splits a "lite" (adopt)
edition from a "managed" (provision) edition.

## Context

Nodes today run Amnezia-built containers (`amnezia-awg`/`amnezia-awg2`/
`amnezia-xray`) originally created by the AmneziaVPN desktop client. Nezia
**adopts** them: `server_config` is opaque, the desired-state `image` field is
empty, and reconcile rewrites clients/peers **in place** (ADR-0005).
`services/desired_state.py` deliberately left the "image sourcing policy"
(registry, tags, upgrades) open, to be decided with agent CP5/CP6 — when the
agent first learns to *create* containers. This ADR closes that open question.

Two things forced the decision:

- ADR-0006 already establishes the AmneziaVPN **admin client is not Nezia's
  management surface** (the agent is). So image-compatibility with that desktop
  client is no longer a reason to keep Amnezia's images.
- Amnezia images lag upstream and ship minimal observability.

Facts (verified 2026-07-22):

- The live node runs **Xray 25.8.3** while upstream XTLS is at **v26.5.x**
  (year-based versioning) — Amnezia updates on its own cadence, behind upstream
  and behind upstream CVE fixes.
- Amnezia's `start.sh` backgrounds `xray` and holds the container with
  `tail -f /dev/null`, so **nothing reaches `docker logs`**; access-log and the
  Xray **StatsService** (per-client traffic API) are off by default.
- **AmneziaWG is fully OSS** — `amneziawg-go`, the kernel module, and tools;
  an official `amneziavpn/amneziawg-go` image (~8.8 MB) exists.

## Decision

### 1. Nezia owns its images for greenfield installs

Build `nezia-xray` (upstream `xray-core`, pinned + CVE-tracked) and `nezia-awg`
(from `amneziawg-go` + tools). This buys the upstream version cadence, real
logging + the Xray StatsService (which feeds traffic accounting and
observability), and freedom to enable modern transports/protocols. It removes
the Amnezia-image dependency for **new** installs only — the ability to manage
**existing** Amnezia servers is preserved by adoption (§6).

### 2. The Xray family is ONE multi-protocol image — not one image per protocol

Xray-core is a single binary that serves VLESS, **VMess**, Trojan, Shadowsocks,
SOCKS/HTTP over any transport (TCP/WS/gRPC/**XHTTP**/QUIC) and security
(TLS/**REALITY**/none) **simultaneously**, as entries in `inbounds[]`. Adding
VMess (or any sibling) is a config block, never a new image; multiple inbounds
coexist in one container/process. **No per-protocol images.**

### 3. Protocol differences live in the reconcile client-model, not the image

The reconcile must generalize from the current VLESS-only shape
(`inbounds[0].settings.clients` = `{id, flow}`) to a **per-protocol client
model**: VLESS/VMess → UUID `id`; Trojan → `password`; Shadowsocks →
`method`+`password` (often per-inbound); and *which* inbound must be
addressable. This is the concrete follow-up that unlocks VMess and friends —
tracked in `session_state.md`.

### 4. Engine boundary: a different engine is a different image (or sing-box)

Non-xray-core engines (**Hysteria2**, **TUIC**) are separate binaries → their
own images. A unified alternative is **sing-box** (one binary covering the
xray-family protocols *and* Hysteria2/TUIC); evaluating a sing-box-based image
is a separate, larger decision, out of scope here. "Better censorship
resistance than AWG" is a **protocol/engine** track (add xray transports / new
engines), NOT an image swap.

### 5. AWG: own the image, keep the AmneziaWG protocol

The value of AWG *is* Amnezia's obfuscation (Jc/S1–S4/H1–H4, I1–I5 signatures)
— there is no "more advanced upstream" to move to; AmneziaWG is the advanced WG.
`nezia-awg` swaps only the **image** (logging, version control, slimness) and
stays on the AmneziaWG **protocol** (v2.0/v3). Dropping AWG entirely would break
existing clients and is not proposed.

### 6. Adoption is image-agnostic (bridge to ADR-0006)

Because `server_config` is opaque and reconcile edits files in place, adoption
does not care whose image runs the container. An Amnezia-helpered server is a
first-class adoption target; own images (§1) and adopted Amnezia images coexist
across the fleet (the container name is per-node). Prerequisite made explicit:
the **adoption importer** (ADR-0006) must import existing clients into the MP DB
**before the first reconcile**, or reconcile will prune the clients it does not
yet know.

### 7. Editions = image-sourcing + fleet scope, on ONE codebase

- **Lite / OSS edition** — agent + adoption + importer + bot/web for **one
  existing** server (single-node; no fleet MP required; no own-image
  provisioning required). Serves the Amnezia self-hoster who just wants web/bot
  management of a server they already installed.
- **Full edition** — fleet MP + own-image provisioning + billing modules
  (behind the ADR-0002 plugin boundary).

Adoption is a **subset** of managed — one codebase, not a fork; "lite" is a
distribution/edition of the OSS core, not separate software.

## Consequences

- **+** VMess and other xray protocols arrive at config + reconcile cost, with
  **zero new images**.
- **+** Own xray/awg images unlock upstream versions, real logging + StatsService
  (observability/accounting), and a new-protocol track — **without losing**
  Amnezia self-hosters, because adoption is image-agnostic.
- **+** The lite edition gives the Amnezia-migration segment a low-friction
  on-ramp and a funnel into Full.
- **−** Nezia takes on image builds + the CVE surface for `xray-core` and
  `amneziawg` (mitigated: CI images, govulncheck, cosign already exist for the
  agent).
- **−** Reconcile gains per-protocol complexity (the client-model), and the
  importer becomes load-bearing for adoption correctness.
- **−** A larger question — consolidate on sing-box? — is deferred, not closed.

## Links

- [ADR-0005 node-agent contract](0005-node-agent-contract.md) ·
  [ADR-0006 onboarding & administration](0006-onboarding-and-administration-model.md) ·
  [ADR-0002 license/plugin boundary](0002-core-license-and-plugin-boundary.md)
- [explanation/openness-strategy.md](../explanation/openness-strategy.md) (standalone
  product, edition funnel)
- `docs/session_state.md` — image-sourcing + per-protocol reconcile follow-ups.
