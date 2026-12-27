---
status: accepted
version: 1.0
type: adr
context: fleet-resilience-smart-entry
tags: [adr, smart-entry, dns, ulm, failover, mtls, acl, zero-trust]
last_audit: 2026-12-27
---

# ADR-0012: Fleet Resilience, Zero-Trust Multi-Exit Failover & Native Go Smart Entry

## Status

**Accepted** (implemented in Nezia `v1.11.0`, extending [ADR-0005](0005-node-agent-contract.md), [ADR-0010](0010-day2-relay-and-smart-entry.md), and [ADR-0011](0011-nezia-v2-unified-go-svelte-sqlite.md)).

## Context

In Nezia `v1.10.0`, multi-node fleets and Mode B Smart Entry (RU Entry -> Foreign Exit split-tunneling) still had five operational gaps:

1. Enabling Fleet mTLS (`:8443`) required editing `/etc/nezia/serve.env` over SSH.
2. Per-interface Stealth Source-IP ACLs (restricting an Exit UDP port strictly to Entry node IPs) were not expressible in `DesiredState`, and `collectLocalVPNPorts()` re-opened local ports publicly.
3. Migrating a Control Plane host required SSHing into every remote agent to rewrite `agent.env`, and restored backups retained stale `cp_ota_node_id` and mTLS leaf SANs.
4. Multi-Exit failover (`table 100`, `fwmark 0x10`, `blackhole` kill-switch) had to be scripted manually, and linking Entry to Exit risked leaking tunnel private keys into Control Plane SQLite.
5. Mode B Smart Entry depended on an external C daemon (`smartdns`, absent from Debian 12 / Ubuntu 22.04 `apt` repos, conflicting with `systemd-resolved` on `:53`, consuming 100+ MiB RAM on large lists) plus external Python list scripts.

## Decision

We upgrade Nezia 2.0 into a **zero-dependency, Zero-SSH fleet platform**:

1. **Declarative Fleet mTLS (`F-01`):** persist `fleet_mtls_addr` in SQLite (`GET/PUT /api/v1/settings/mtls`, `--mtls-addr` CLI flag, WebUI *Settings → Security* and 1-click CTA in `EnrolNodeModal`) with graceful `EX_TEMPFAIL (75)` restart and automatic `table inet nezia_mtls` + `nezia_input` reconciliation.
2. **Per-Interface Stealth Source-IP ACL (`F-02`):** add `node_interfaces.allowed_sources` (migration `0006_interface_acl.sql`, preserved across adopts), deliver `DesiredState.PortACLs`, exclude restricted ports from public `udp/tcp dport` sets (including `collectLocalVPNPorts()`), and emit scoped `ip/ip6 saddr` rules in `table inet nezia_input` with SSH anti-lockout protection.
3. **Control Plane Promotion & Fail-Closed Zero-SSH Rebind (`F-03`):**
   - `nezia promote-cp` and `nezia backup restore --promote-cp` clear `cp_ota_node_id` and rotate **only** the leaf `nezia-fleet-mtls.{crt,key}` while preserving Root CA (`ca.{crt,key}`), so all enrolled agents continue trusting the promoted host.
   - `DesiredState.RebindCP` (`POST /api/v1/nodes/{id}/rebind-cp` & `/api/v1/fleet/rebind-cp`) enforces **probe-before-mutate**: agents probe `NewURL` before writing `.bak` backups and updating `agent.env`/`pki/*`, report back to the old CP, and restart via `EX_TEMPFAIL (75)`.
4. **Zero-Trust Multi-Exit Backbone & `table 100` Failover (`F-04`):**
   - 1-click `LinkExitNode` (`POST /api/v1/nodes/{id}/uplinks/link`) follows **On-Host Keygen + Public-Key Exchange**: Entry generates its Curve25519 keypair locally (`chmod 600`, `Table = off`), reports only its `PublicKey` in `Report.Uplinks`, and CP automatically registers the `infra` peer on Exit **and** appends Entry's public IP to Exit's Stealth ACL (`F-02`) if enabled. **Zero tunnel private keys enter SQLite.**
   - `internal/dataplane/uplink` manages `ip rule fwmark 0x10/0x10 lookup 100`, fail-closed `blackhole default metric 100` kill-switch, and a `SO_BINDTODEVICE` + AWG handshake hysteresis watchdog with `uplink.failover` / `uplink.recovered` Telegram alerts.
5. **Embedded Native Go DNS Engine & Pure-Go Amnis ULM 2.0 (`F-05`):**
   - Replace external `smartdns` and `python3` with a **zero-external-binary, zero-new-dependency** stack inside `nezia-agent`:
     - Pure-Go `internal/core/ulm` (17-list Amnis catalog parity, 8-format stream normalizer, zero-allocation reversed-label `RadixEngine`, strict DIP isolation).
     - Embedded Go UDP/TCP DNS proxy (`internal/dataplane/smartentry`, `:5353` via transparent `nft redirect` from `client_ifaces :53` — zero conflict with `systemd-resolved`), split-upstream DoH/DoT (`SO_MARK=0x10` for VPN domains so queries exit through `table 100`; direct WAN for RU/bypass domains), bounded LRU/TTL + singleflight + RFC 8767 serve-stale cache, optional AAAA filter on VPN domains, synchronous `@vpn_dst` injection before client reply (with in-memory dedup), live query log, and domain probe.
     - Non-destructive `table inet brain` (`/etc/nftables.d/nezia-brain.nft`): ULM syncs flush `@vpn_cidr`/`@bypass_cidr` without wiping live `@vpn_dst` entries, preserving active streams.

## Consequences

- **Positive:** zero external DNS binaries or `.deb` downloads across all Linux distros; zero `systemd-resolved` port `:53` conflicts; ~5–15 MiB RAM footprint with 0 ms hot-reload on ULM updates; strict Zero-Trust ADR-0005 key locality on both Entry and Exit ends; seamless `Safe Adoption` of existing hosts (automatically disabling legacy `smartdns.service` once `:5353` owns traffic).
- **Trade-offs:** adds ~1,100 lines of maintained Go code across `internal/core/ulm`, `internal/dataplane/uplink`, and `internal/dataplane/smartentry` (all decomposed into ≤ 250-line files with full hermetic race-tested coverage).
