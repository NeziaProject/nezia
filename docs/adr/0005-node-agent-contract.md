---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, node-agent, control-plane, desired-state, pull-only, n1, n2, contract]
last_audit: 2026-11-25
---

# 0005 — Node-agent contract (pull-only desired-state)

**Status:** Accepted (2026-07-18). Realises Wormhole **MP-C1** (desired-state) +
**MP-C2** (node-agent API) + **MP-N2** (control-plane security) on the Nezia side.
This is the **specification the N2 Go agent implements** and the MP-side seam N1.2
builds. Consumes [ADR-0003 (Nezia)](0003-roadmap-realignment.md) /
[ADR-0004](0004-repository-topology.md); upstream:
`~/projects/wormhole-project/docs/concepts/management-plane/mp-requirements.md`.

## Context

N1.2 must let Nezia drive a **remote** node instead of the local Docker socket. A
deep review found the current model (imperative **push** — the API dials the
socket and runs exec-by-exec) is the **opposite** of what Wormhole ADR-0003 / MP-N2
mandate: **pull-only** (the centre never dials a node; zero inbound ports; the
agent phones home over an mTLS overlay and reconciles to a target state). This also
resolves audit **A1** (imperative scripting → declarative desired-state + reconcile).

**Path chosen: B — uniform.** Nezia never runs on a node (MP-N1: off-fleet MP), so
there is **no local-socket path for nodes at all** — every node, including in
dev/test, runs the agent and speaks this contract. This kills audit **A2**
(single-host pinning) and **A3** (`docker.sock` = root on host) outright. Build it
once, no dual model to unwind later.

## Decision

A **pull-only HTTP/JSON contract** the agent calls over the node↔MP mTLS overlay
(Nebula/WireGuard — overlay choice is a node-runtime concern, out of scope here).
The agent initiates **all** communication; the MP only responds.

### Endpoints (MP serves; agent calls; mTLS client cert = node identity)

| Method | Path | Purpose |
|--------|------|---------|
| `POST` | `/agent/v1/register` | Enrol/announce: `{agent_version, schema_versions[], capabilities}`. MP binds the cert's node identity to its `Node` record, returns `{node_id, poll_interval}`. |
| `GET`  | `/agent/v1/desired-state` | Pull **this node's** target state (least-privilege — never the fleet). Conditional on `If-None-Match: <generation>` → `304` when unchanged. |
| `POST` | `/agent/v1/report` | Report `{reconciled_generation, health, containers[]?, provisioning_results[]?, traffic[]?}` — the list fields are optional (omitted, not null, when empty: Go `omitempty`); a 304-heartbeat report carries only generation + health. |

**Lifecycle is declarative, not imperative:** provision / deploy / rotate / retire
are expressed **inside the desired-state** (new containers, new image tags, new
keys/`expires_at`, a `draining` flag) — the desired-state *is* the command channel.
No separate command endpoint (keeps pull-only intact).

### Desired-state schema (MP-C1), computed from the MP DB per pull

```json
{
  "schema_version": "1.0",
  "node_id": "exit-01",
  "generation": 43,
  "hardening_profile": "wormhole-exit",     // opaque ref; Nezia core does not interpret it
  "containers": [
    {"name": "amnezia-awg", "protocol": "awg", "image": "…",
     "server_config": { /* AWG 2.0 server params */ },
     "peers": [{"public_key": "…", "allowed_ips": "10.8.1.2/32", "preshared_key": "…"}]},
    {"name": "amnezia-xray", "protocol": "xray", "image": "…",
     "server_config": { /* Reality params */ }, "clients": [{"id": "…"}]}
  ],
  "routes": { /* opaque Wormhole routing data, passed through, never interpreted by core */ },
  "state": "active"                          // or "draining" (retire)
}
```

`generation` bumps on every change; the agent reconciles containers/peers to match
and reports the generation it reached. **Peer key material is MP policy, not the
agent's concern:** the MP puts public keys (server-generated, or client-supplied
via the future AGW/N3 path) into `peers`; the agent only reconciles wg/xray config
to match. This keeps key-generation strategy (server vs client) orthogonal to this
contract.

**MP-side keygen (CP5).** On an agent-managed node the MP has no container access,
so it generates the AWG client keypair + PSK itself (`cryptography` X25519,
`services/vpn/keygen.py`) and allocates the peer IP from the DB — never by
scraping `wg0.conf`. The client's `vpn://` URI needs the server's **public**
params (public key, public endpoint, obfuscation knobs), which live in an
**explicit, non-opaque** `Node.awg_client_params` column — separate from the
opaque `awg_server_config`, and never interpreted by the MP. `awg_client_params`
is populated at node enrolment (ADR-0006); until it is, the peer is still
delivered but the URI is deferred. **A `provisioning` config is in the
desired-state** (not only `active` ones): its key material must reach the node
*before* the agent reports the generation that activates it — otherwise
activation would mark a config active whose peer was never delivered.

**AWG `server_config` format (CP5).** AmneziaWG evolves fast — v1.5 (`wg`,
`wg0.conf`) → v2.0 (`awg` fork, `awg0.conf`, adds `S3/S4` + `I1-I5`) → v3
pre-release (`HeaderProtectionKey`, `ContentPaddingMultiple`, `RekeyAfterTime`).
So `server_config` is a **version-discriminated, passthrough** envelope
(`schemas/agent.py::AwgServerConfig`):

```json
{
  "version": "2.0",                          // 1.5 | 2.0 | 3
  "tool": "awg",                             // wg (v1.5) | awg (v2.0+)
  "config_path": "/opt/amnezia/awg/awg0.conf",
  "listen_port": 49327,
  "interface": { "Jc": "…", "S1": "…", "S3": "…", "H1": "…" }
}
```

`tool` + `config_path` tell the agent **how** to sync (`wg`/`awg syncconf`, which
file); `interface` is the opaque `[Interface]` obfuscation map, written by the
agent **verbatim** — the MP never interprets the values, so a new protocol
version extends the map with **zero schema change** on either side. The **server
private key is NOT in `server_config`**: it already lives in the container
(`wireguard_server_private_key.key`), so the agent keeps the existing server
identity and only re-syncs peers + obfuscation params. A node may run multiple
AWG versions at once (the test node runs both v1.5 and v2.0), each its own
`ContainerSpec` with its own `server_config`.

### Report schema (agent → MP)

```json
{
  "reconciled_generation": 43,
  "health": "healthy",                       // healthy | degraded | error
  "containers": [{"name": "amnezia-awg", "status": "running"}],
  "provisioning_results": [{"generation": 43, "ok": true, "detail": "3 peers synced"}],
  "traffic": [{"client_id": "…", "rx": 12345, "tx": 6789}]
}
```

Provisioning is **asynchronous**: a user request → MP writes the peer into the
node's desired-state (generation++) → agent pulls, reconciles, reports → MP marks
the config active and notifies the user. This fits Nezia's existing
request → approve → notify flow (`RequestProcessor` + notifications).

### Security (MP-N2)

- **mTLS on the overlay**: agent authenticates with a per-node client cert from the
  internal CA; the MP serves each node **only its own** desired-state (cert → node
  → its state). The node accepts nothing not signed by the CA; zero inbound ports.
- **Least-privilege / blast-radius = one node**: a node never learns the fleet map;
  its secrets (PSKs, keys) are its own, delivered via `systemd-creds` on the node.
- **Contract stability (MP-N4)**: `schema_version` is semver with backward
  compatibility; the agent declares supported versions at `register`.

## Consequences

- **+** One control model everywhere (pull desired-state); audit A1/A2/A3 all closed;
  matches the accepted Wormhole architecture with no dual-model debt.
- **+** This document is the **acceptance spec for N2** (the Go agent) and the MP-side
  N1.2 work: serve the three endpoints, generate desired-state from the `Node` +
  `VPNConfig` tables, ingest reports, drive provisioning asynchronously.
- **−** The current **imperative provisioning is replaced** by desired-state
  generation; the `VPNDockerController` / `NodeConnection` push path (A6) is retired
  for nodes (it stays only as the transitional single-host runtime until N2 lands).
- **−** **Front-loads N2 and the MP relocation** (MP off the VDS onto home infra,
  MP-N1). Nothing remote works before the agent exists; dev/test needs a real agent
  node (a VM / the R&D VDS) — deliberately, so tests match the real topology.
- **−** Provisioning latency is now bounded by the poll interval (seconds), not a
  synchronous socket call — acceptable, and the request/notify flow already absorbs it.

## Refinement — Production Reality (2026-11-25)

Live production deployment (`entry-1` ↔ `eu-exit-1`) validated the pull-only
contract and refined three operational details that are now accepted baseline:

1. **Transport & Auth:** A WireGuard/AmneziaWG encrypted overlay (`awg-nl`,
   `10.200.1.0/30`) combined with per-node `X-Node-Token` (`sha256` in
   `nodes.agent_token_hash`, fail-closed) provides transport encryption, mutual
   peer authentication, and least-privilege node isolation without requiring a
   second mTLS/Nebula CA layer.
2. **Host-Kernel Mode (`container="host"`):** In addition to Docker containers,
   `nezia-agent` reconciles native Linux host-kernel `amneziawg` DKMS
   interfaces (`awg-clients`), using the same desired-state envelope.
3. **Contract Capabilities:** Production agents advertise and execute
   `audit-v1` (D-47 host + D-50 protocol posture reported in `last_audit`),
   `adopt-v1` (idempotent peer import on initial register when
   `desired_generation == 0`), `traffic-v1` (per-peer `rx`/`tx` and
   `last_handshake`), and declarative `hardening_profile="enforce-d47"`.

## Deferred / out of scope (do not block this contract)

- **Key-generation strategy** (server- vs client-generated, AGW envelope) → N3 / the
  AGW contract (MP-C3).
- **Overlay choice** (Nebula vs WireGuard) and node hardening/runtime → node-runtime
  ADR (Wormhole ADR-0001 area).
- **Openness** of the agent repo (N2) → still the owner's open decision; does not
  affect this contract.

## Links

- Upstream: `wormhole-project/docs/concepts/management-plane/mp-requirements.md`
  (MP-C1/C2, MP-N2/N4) · `reference/deployment-topology.md` (off-fleet MP, overlay)
- Nezia: [roadmap.md](../roadmap.md) (N1.2) · [ADR-0011](0011-nezia-v2-unified-go-svelte-sqlite.md)
