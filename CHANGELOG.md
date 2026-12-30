# Changelog

All notable public releases of **Nezia** are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/).

## [1.13.1] - 2026-12-30

### Added

- **Control Plane Access Guidance (CLI & WebUI):**
  - Added a dedicated **Control Plane Access** block to `nezia status` printing live VPN URL (with allowed client interfaces, self-signed TLS and client Split Tunneling guidance), exact `ssh -N -L` command using the active `NEZIA_LOOPBACK_ADDR` port and SSH port, public HTTPS domain (when configured), and Fleet mTLS `:8443` agent-only notice.
  - Clarified `nezia bootstrap` Day-1 handoff with explicit Step 1 / Step 2 instructions for `vpn://` import, self-signed certificate acceptance, Split Tunneling exceptions, and accurate loopback port tunneling.
  - Extended `GET /api/v1/settings/domain` with `vpn_url`, `vpn_ip`, `vpn_interfaces` (excluding `infra` interfaces), `loopback_addr`, `ssh_port`, `ssh_tunnel_cmd`, and `mtls_addr`, and added a copy-ready **How to Access Control Plane** card to WebUI *Settings → General*.
- **Live Host CPU% & Per-Interface Telemetry:**
  - Added `/proc/stat` delta CPU usage sampling (`ParseProcStatCPU` with `load_avg_1 / NumCPU` initial fallback) to `audit.InspectSystem` so CPU gauges populate accurately in both the Dashboard Host Strip and `NodeTelemetryCard`.
  - Populated real native interface names (`awg0`, `awg-roam`, etc. instead of `"host"`) and per-interface `online_peers`, `rx_bytes`, `tx_bytes`, and `last_handshake` in `VPNInstanceAudit` (`runner/host_ops.go`, `cli/status.go`).

### Fixed

- **Live Node Telemetry Switching & Dashboard Scoping:**
  - Fixed a Svelte 5 `each_key_duplicate` runtime error in `NodeTelemetryCard.svelte` when switching between multi-interface hosts (previously caused by duplicate `"host"` instance keys and identical warning strings), added port-based interface name/traffic fallback for older agents, and keyed `<NodeTelemetryCard>` by node ID in `NodesPage.svelte`.
  - Scoped the Dashboard **Daily Traffic (7d/30d)** chart (`TrafficChart.svelte`) and **Security Posture** KPI card to the selected node in the Host Strip with an explicit scope badge (`All nodes` / `<node name>`), and wired `TopologySvg` node clicks on the Dashboard to open `Nodes` directly on the clicked node.
- **Post-`v1.13.0` Operational Polish:**
  - Added case-insensitive directive deduplication and first-match OpenSSH semantics when merging `/etc/ssh/sshd_config.d/00-nezia-hardening.conf` (`audit/ssh_dropin.go`).
  - Stopped and disabled `awg-quick@*.service` units during `nezia uninstall --keep-vpn=false`, and switched AWG 3.1+ setup scripts from `systemctl enable --now` to `systemctl enable` + `systemctl restart` so stale oneshot `active (exited)` units never skip bring-up.
  - Added 250ms search debounce and async race guards to `UsersPage.svelte` and `SettingsOps.svelte`.

### Documentation

- Refreshed all four documentation and README screenshots (`web-desktop.png`, `web-server.png`, `web-mobile.png`, `sub-delivery.png`) on a clean RFC 5737 Nezia 2.0 demo fleet.

## [1.13.0] - 2026-12-29

### Security

- **Control Plane Hardening & Least Privilege:**
  - Restricted `GET/PUT /api/v1/settings` to an explicit operator-key allowlist so sealed secrets (`s3_secret_key_enc`, `bot_token_enc`, `totp_secret_enc`, etc.) are never exposed or writable via the generic settings endpoint.
  - Made `DesiredState.SetupAWG` strictly declarative: `nezia-agent` synthesizes the AWG 3.1+ setup plan locally via `vpn.BuildAWG31Plan` instead of executing raw script bodies received over `/agent/v1/desired-state`.
  - Removed `/agent/v1/*` routes from the public ACME `:443` listener (`PublicHandler()`), keeping agent traffic exclusively on loopback, Unix socket, and `:8443` mTLS.
  - Unified stealth 404 responses (`writeStealthNotFound`) across public `:443` and `/sub`/`/invite` paths to strip security and correlation headers for byte-identical anti-probing behavior, and validated `r.Host` (`isSafeSubHost`) on subscription links.
  - Hardened HTTP rate limiting to bucket IPv6 addresses by `/64` prefix and fail closed when saturated instead of flushing the tracker map.
  - Staged TOTP re-enrollment under a pending key until verified (preventing active 2FA from being disabled prematurely), validated `/setup` passwords before consuming single-use setup tokens, verified admin ownership on session revocation, and made bot OTP consumption atomic with automatic stale-row pruning.
  - Enforced `O_EXCL` + `fsync` fail-closed initialization for `master.key` and Root CA (`MaxPathLenZero: true`, forbidding `"ca"` as leaf name), and enforced strict allowlist, cumulative uncompressed size caps, and manifest completeness during backup restore.
  - Blocked reserved WireGuard/AWG hook keys (`PreUp`, `PostUp`, `PreDown`, `PostDown`, `Table`, `SaveConfig`, `FWMark`) in `extra_params` and `ParseAWGFull` (case-insensitively), quoted bash heredocs in AWG setup plans, validated `I1`/client config fields against newline injection, and validated ULM feed URLs and 64-hex SHA-256 checksums.
  - Enforced TLS 1.3 and GitHub release host allowlist on OTA redirects, disabled redirects on agent/CLI HTTP clients, verified `node.ID == cp_ota_node_id` on CP OTA triggers, and restricted local `serve.env` `NEZIA_SERVICE_TOKEN` auto-attachment in the CLI strictly to loopback URLs.
  - Hardened `nezia-input` firewall rules so `UntrustedVPNIfaces drop` precedes `meta mark 0x4e5a4d54 accept` (splitting `awg*`/`wg*` matches), enforced `set -e` in `nezia-nftables.service`, validated SSH keys with `ssh.ParseAuthorizedKey`, preserved existing `00-nezia-hardening.conf` keys on merge, and rejected private/reserved/loopback/`/0` CIDRs in ULM normalizer and Smart Entry DNS `@vpn_dst` injection.

### Fixed

- **Multi-Exit Uplinks, Dataplane & Smart Entry:**
  - Added per-uplink `SO_MARK` (`0x4e5a0000 | (idx+1)<<8`) and dedicated probe routing tables (`1001+idx`, `pref 90`) so `Table = off` uplinks are probed over their actual tunnel; moved `readLatestHandshakeAge` after probe dialing; made `SwitchActive` idempotent to recover `table 100` after external `awg-quick` restarts; fixed `uplink.recovered` alerting and in-place Exit infra peer key rotation.
  - Moved TCP MSS clamping rules ahead of `accept` verdicts in `table inet nezia_uplink` and `table inet brain`, added `meta nfproto ipv4` on `prerouting_dns`, and ensured `SmartEntry` starts its periodic `syncLoop` even if initial `SyncNow` fails.
  - Fixed Smart Entry DNS caching and failover: included `q.Class` and transport in cache keys, rejected caching `SERVFAIL`/`REFUSED`/`TC=1`, added failover on `SERVFAIL`/`REFUSED` with 5-minute primary DoH recovery, bounded concurrent TCP handlers (semaphore 64), and switched `@vpn_dst` set updates to atomic `destroy`+`add` (with `delete`+`add` fallback) to refresh TTLs on kernels `< 6.11`.
  - Fixed L4 Relay byte counters by moving `nezia-relay-in-*`/`out-*` accounting to `chain forward` (`priority -5`), skipping unnecessary table recreation when rules are unchanged, blocking loopback targets, and reconciling `nezia_input` before `relay.Sync`.
  - Made `awg.Sync` fail closed on `awg-quick strip` (`mktemp` + `test -s`) with config and kernel-route rollback on failure, preserved `Endpoint`/`PersistentKeepalive` in desired-state and config parsing, and added `server.json` rollback on Xray restart failure.
  - Eliminated binary downtime window during OTA self-update via `tmp.Sync()` + single atomic `os.Rename`, resolved `os.Executable()` before CP OTA, and deferred advancing `r.etag`/`r.generation` until post-apply operations succeed.
- **Control Plane, SQLite & Delivery:**
  - Split `UpdateNodeReport`/`UpdateNodeStatus` from full node writes with `MAX(desired_generation, ?)` and `ReconciledGeneration <= DesiredGeneration` clamping to prevent lost generation bumps during concurrent heartbeats.
  - Normalized SQLite timestamps to fixed-width RFC 3339 nanoseconds (`0007_normalize_timestamps.sql`), preserved invite redemption history across peer deletions (`0008_invite_redemptions_preserve.sql`), serialized invite redemption and peer provisioning, and added panic-safe rollback in `withWriteTx`.
  - Removed hardcoded 100-peer truncation (`Limit: -1`) in `BuildDesiredState`, `activateProvisionedPeers`, and `MigrateNodeConfigs`; expanded `computeDesiredETag`; fixed IPv6 host extraction via `net.SplitHostPort`; preserved split-tunnel `AllowedIPs` on peer reissue; refused expired peers in delivery; fixed S3 `keep_last=0` and `s3Mu` concurrency; cleared `public_base_url` when domain is cleared; added 1-minute error TTL on `updateCache`.
- **Blueprint, CLI, MCP & Telegram Bot:**
  - Added `yaml:` tags to `MeshRule`/`MeshPolicy`, propagated blueprint list errors, and rejected self-links.
  - Fixed `nezia peer export -format conf`, URL-escaped query filters in CLI/MCP, fixed JSON-RPC `id: 0` and notification handling in `nezia mcp`, stopped/restarted `nezia.service` cleanly around root `nezia backup restore`, and hardened `deploy/bootstrap/install.sh` checksum verification and tag parsing.
  - Hardened Telegram Bot: refused non-private group/channel chats, serialized `Reload`/`Stop` via `reloadMu` (fixing HTTP 409 orphaned pollers), failed closed on backup passphrase decrypt errors, recorded `backup_last_at` only after delivery, rejected bare `"@"` transfers, clamped peer pagination, blocked disabled/expired peers for non-admins, paginated admin alerts beyond 100 users, and made label truncation UTF-8 rune-safe.
- **WebUI & Progressive PWA:**
  - Fixed `App.svelte` bootstrap re-running on theme changes (`onMount` + `sseStatusUnsub` cleanup), expanded `SSE_EVENTS` for all backend event types, and moved `DashboardPage`/`SettingsUpdates` initial subscription to `onMount`.
  - Returned `404 Not Found` (instead of `index.html`) for missing `/assets/*` and static files in `spa.go`, bumped SW cache to `nezia-shell-v4`, and refused caching `text/html` responses for static assets (preventing stale cache poisoning after CP OTA).
  - Fixed async race conditions and stale state across `PeerDrawer`, `SmartEntryPanel` (canceling pending debounced saves on node switch), `NodeMeshPanel`, and `NodeUplinksCard`; preserved computed peer traffic/stale fields on `PATCH`; validated numeric Telegram IDs in `SettingsSecurity`; computed monotonic traffic deltas per-node in `TrafficChart`; eliminated double OTP pollers in `LoginPage`; validated `https://` release links in `SettingsUpdates`.

## [1.12.2] - 2026-12-28

### Fixed

- **Peer Listing `node_name` (`N-8`, P2):**
  - Added `node_name` (`NodeName`) to `domain.Peer` and populated it from the resolved node in `GET /api/v1/peers` and `GET /api/v1/peers/{id}`, so `nezia peer list` (human and `--json`) and API consumers display the owning host for every peer across multi-node fleets.
- **Smart Entry Live `@vpn_dst` Telemetry After Agent Restart (`N-9`, P2):**
  - Added `NFTInjector.SyncFromKernel` (parsing `nft -j list set inet brain vpn_dst` with per-element remaining `expires` TTLs) and wired it into `smartentry.Coordinator.SyncNow`, preserving accurate `vpn_dst_live_count` and in-memory dedup immediately after `nezia-agent` restarts without waiting for new DNS queries.
- **CLI Section Banner Polish (`N-10`, P3):**
  - Removed redundant `"Nezia "` prefixes from CLI `Printer.Banner` titles (`Blueprint Plan`, `Blueprint Apply`, `Fleet Status`, `Fleet Healthcheck (6-Stage)`, `CLI Context`, `Interactive Installer (2.0)`), eliminating duplicate `◆ NEZIA Nezia ...` headers.
- **Legacy Pre-`v1.11.2` Agent Systemd Unit Diagnostics (`N-11`, P3):**
  - Added `agent_unit_legacy` detection (`audit.IsLegacyAgentUnit`) for hosts whose `nezia-agent.service` lacks `SuccessExitStatus=75 76` / `RestartForceExitStatus=75 76` or keeps `ProtectSystem=full|strict` without an override.
  - Surfaced a non-fatal warning and remediation hint in `nezia doctor --fleet` (`baseline` stage, without penalizing Dashboard audit score) and documented the one-liner drop-in refresh in `docs/how-to/deployment.md`.

## [1.12.1] - 2026-12-28

### Fixed

- **Systemd `exit 75` Restart Regression (`N-7`, P0):**
  - Added `RestartForceExitStatus=75 76` alongside `SuccessExitStatus=75 76` in `deploy/systemd/nezia-agent.service`, `deploy/systemd/nezia.service`, `RenderAgentUnit`, `RenderServeUnit`, `renderRemoteAgentUnit`, and the self-healing agent drop-in (`agentOTADropInBody` + `unitHasRequiredAgentDirectives` in `internal/dataplane/runner/host_ops.go`).
  - Fixes a `v1.11.2` / `v1.12.0` regression where systemd treated `EX_TEMPFAIL` (`75`) as a clean exit under `Restart=on-failure` and left `nezia-agent` stopped (`inactive (dead)`) after Zero-SSH OTA, `rebind-cp`, or drop-in self-heal.
  - **One-time upgrade note for hosts currently running `v1.11.2` or `v1.12.0`:** Because the existing `/etc/systemd/system/nezia-agent.service.d/nezia-ota.conf` on those hosts lacks `RestartForceExitStatus=75 76`, an in-place agent OTA from `v1.11.2`/`v1.12.0` → `v1.12.1` will replace the binary and exit cleanly once (`systemctl start nezia-agent` or upgrading via `nezia update` will bring up `v1.12.1`, which then immediately self-heals the drop-in and cleanly restarts itself).
  - Added regression tests (`TestSystemdUnitsForceRestartOnSuccessExitStatus75`, `TestAgentOTADropInForcesRestartOnExit75`) asserting `RestartForceExitStatus=75 76` is always present whenever `SuccessExitStatus=75 76` is combined with `Restart=on-failure`.
- **CI Security Scan (`gitleaks`):**
  - Allowlisted the synthetic test token fixture strictly under `*_test.go` in `.gitleaks.toml` and replaced it with a low-entropy test marker in `internal/cli/remote_cli_test.go`.

## [1.12.0] - 2026-12-28

### Added

- **Remote Thin CLI (`nezia login` / `logout` / `context`, `fleet`, `peer`, `smart-entry probe` — ADR-0013):**
  - Added context-aware CLI client (`internal/cli/apiclient.go`, `login.go`, `fleet_cli.go`, `peer_cli.go`) storing `0600` credentials in `~/.config/nezia/context.yaml` (with automatic local `/etc/nezia/serve.env` fallback on the Control Plane host).
  - Added remote `--json` commands: `nezia fleet status`, `nezia fleet link`, `nezia peer list`, `nezia peer export <name> --format vpn-uri|conf --qr`, and `nezia smart-entry probe -node <name> -domain <host>`.
- **Unified 6-Stage Fleet Diagnostics (`GET /api/v1/fleet/doctor`, `nezia doctor --fleet`, `FleetHealthModal`):**
  - Implemented zero-SSH 6-stage fleet self-test (`internal/core/fleet/doctor*.go`) inspecting heartbeat/versions, firewall/CVE isolation, tunnel liveness (`TX > 0, RX == 0` & `routed_cidrs`), Multi-Exit failover/RTT, Mode B Smart Entry DNS/`@vpn_dst`, and D-47 host baseline with deterministic PASS/WARN/FAIL exit codes (`--strict` fails on warnings).
  - Added one-click **Healthcheck** modal (`FleetHealthModal.svelte`) in WebUI `NodesPage` with per-node 6-stage checklist and remediation hints.
- **One-Step Inter-Node Link (`POST /api/v1/fleet/links`, `nezia fleet link`, `NodeUplinksCard`):**
  - Implemented declarative `CreateFleetLink` (`internal/core/fleet/links*.go`) supporting `primary-exit`, `backup-exit`, and `mesh` roles by node name or ID, optionally auto-provisioning an isolated `infra` AWG 3.1+ interface (`dtls`/`quic` + Stealth ACL) on standalone targets and automatically populating Stealth ACL on target `infra` interfaces.
  - Upgraded `NodeUplinksCard.svelte` to use the unified `/api/v1/fleet/links` endpoint with role selector (`Primary Exit` / `Backup Exit`) and auto-infra option.
- **Declarative Scenario Blueprints (`internal/core/blueprint`, `nezia plan` / `nezia apply`, `ScenarioWizardModal`):**
  - Added pure-Go YAML/JSON blueprint engine (`go.yaml.in/yaml/v3`) with 3 built-in scenario presets (`home-gateway`, `roam-lan-mesh`, `ru-entry-smart`), non-destructive `Plan()` diff previews, and idempotent `Apply()`.
  - Added `GET /api/v1/fleet/blueprints/presets`, `POST /api/v1/fleet/blueprints/{plan,apply}`, CLI `nezia plan` / `nezia apply`, and the 3-step **Deploy Scenario** wizard (`ScenarioWizardModal.svelte`) in WebUI `NodesPage`.
- **Built-in Zero-Dependency Stdio MCP Server (`nezia mcp`):**
  - Added standard JSON-RPC 2.0 stdio MCP server (`internal/cli/mcp_server.go`, `mcp_tools.go`) running strictly **read-only by default** (`nezia_fleet_status`, `nezia_fleet_doctor`, `nezia_peer_list`, `nezia_smart_entry_probe`, `nezia_blueprint_plan`), with guarded write tools (`nezia_fleet_link`, `nezia_blueprint_apply`, `nezia_uplink_switch`, `nezia_smart_entry_sync`) gated behind explicit `--allow-write`.
- **Atomic `bootstrap`, Streamlined `promote-cp` & 1-Click Rebind All:**
  - Added `--ssh-port` and `--stealth-acl` to `nezia bootstrap --harden` (`internal/cli/bootstrap_atomic.go`).
  - Added `-mtls-addr auto` (auto-detecting host IP `:8443`) and automatic `NEZIA_SERVICE_TOKEN` initialization in `nezia promote-cp` / `nezia backup restore -promote-cp`.
  - Added 1-click **"Use This CP & Select All"** action in `SettingsRebindCP.svelte` and expanded WebUI `help.ts` with topics for Fleet Healthcheck, One-Step Fleet Link, and Scenario Blueprints (36 bilingual topics).

## [1.11.2] - 2026-12-28

### Added

- **WebUI Contextual Floating Help System & Quick Guide (`HelpTip`, `HelpDrawer`, `help.ts`):**
  - Added a 4-tier Obsidian & Gold contextual help system with 33 bilingual (RU/EN) topics covering KPIs, node roles, Kernel/Userspace engines, CPS `I1`/SNI, Manage Mode, Network Roles, Stealth Source-IP ACL, Roam & Home LAN Mesh, TCP MSS Clamping, `Routed CIDRs`, Multi-Exit Zero-Trust Uplinks & `table 100` Kill-Switch, Mode B Smart Entry (`ULM 2.0`, Go DNS `:5353`, DoT/AAAA filters, Domain Probe), D-47 / Zero-SSH Hardening, Fleet mTLS `:8443`, Zero-SSH Rebind CP, Zero-Exposure ACME domains, Argon2id backups, S3 off-site retention, and 1-Click OTA.
  - Built viewport-aware floating `<HelpTip>` popovers (hover-intent + hover-bridge + click-pin on desktop, tap-friendly on mobile PWA, `position: fixed` auto-flip so popovers never clip inside cards or modals) with **"Read more in guide →"** deep-links.
  - Added slide-over `<HelpDrawer>` (accessible via the `?` button in `AppShell` or pressing `?` anywhere) with route-aware **"Relevant to this page"** recommendations, instant RU/EN/keyword search, category filters, and a persistent **"Show inline (?) help tooltips"** preference (`localStorage: nezia_hints`, also toggleable in *Settings → General*).
- **Bootstrap `--no-default-peer` & Orphaned Local Peer Detection (`N-6`):**
  - Added `--no-default-peer` flag to `nezia bootstrap` to skip creating a placeholder Day-1 peer when provisioning a backup restoration target, and added orphaned local peer detection/warnings in `nezia promote-cp` / `nezia backup restore -promote-cp`.

### Fixed

- **Hot-Sync Kernel Routes for `routed_cidrs` (`N-1`, P0):**
  - Added `syncPeerRoutes` (`internal/dataplane/awg/routes.go`) invoked right after `awg syncconf` in `awg.Sync` to idempotently reconcile Linux kernel routes (`ip [-6] route replace <cidr> dev <iface>` / `ip route del`) for peer `AllowedIPs` outside the interface's connected subnet (such as router LAN `routed_cidrs`), eliminating silent Site-to-Site / `awg-roam -> LAN` leaks until interface restart.
  - Added `audit.CheckPeerRoutedCIDRs` (`internal/dataplane/audit/routes_audit.go`) to `nezia-agent` audit reports and `nezia doctor` to verify every active peer's `routed_cidrs` resolves via `dev <iface>`.
- **Inter-Tunnel `forward policy drop` & Transit/Infra `input` Isolation (`N-2`, P1):**
  - Extended `table inet nezia_input` (`internal/dataplane/audit/d47_nft.go`) with `chain forward { type filter hook forward priority 0; policy drop; }` accepting `ct state established,related`, `meta mark 0x4e5a`, and `iifname { "awg*", "wg*" } oifname "<wan>" accept` (preserving internet egress while isolating tunnels unless explicitly bridged in `nezia_mesh` / `nezia_uplink` / `brain`), and narrowed `nezia_awg_*` forward marking in `awg31_conf.go` to `oifname "${WAN}"`.
  - Added `DesiredState.UntrustedVPNIfaces` (all `network_role=infra` interfaces and F-04 uplinks) to drop inbound host management access (`:443` WebUI / SSH) from transit/backbone interfaces before blanket `iifname { "awg*", "wg*" } accept` while keeping `meta mark 0x4e5a4d54` mTLS working; synced `nezia_input` automatically whenever `MTLSFirewall`, `PortACLs`, or `UntrustedVPNIfaces` change.
- **Managed F-04 Uplink Cold-Boot Persistence (`N-3`, P1):**
  - Updated `uplink.Manager.EnsureInterfaces` to run `systemctl enable awg-quick@<name>` for enabled managed uplinks and `systemctl disable awg-quick@<name>` for disabled ones so backup uplinks survive cold reboots cleanly.
- **Smart Entry Domain Probe Catalog Evaluation & Systemd Exit Status (`DX §5`):**
  - Updated `POST /api/v1/nodes/{id}/smart-entry/probe` (`internal/platform/httpapi/smart_entry_probe.go`) to compile enabled builtin/external ULM catalog lists (with a 15-minute in-memory + disk-fallback cache and IPv4 CIDR matching) instead of evaluating only `custom_vpn`/`custom_bypass`, so catalog domains like `youtube.com` report their exact `vpn` route and list ID immediately.
  - Added `SuccessExitStatus=75 76` to `deploy/systemd/nezia-agent.service`, `RenderAgentUnit`, and the self-healing `nezia-ota.conf` drop-in so planned OTA/Rebind (`EX_TEMPFAIL 75`) and kernel-upgrade reboot (`76`) exits do not log `Failed` in `journalctl`.
- **DTLS `I1` Audit Consistency & `unattended-upgrades` Hardening (`N-4`, `N-5`, P2):**
  - Updated `audit.LintAWGInterface` to sum all static `<b 0x...>` byte blocks when checking the `>= 100 B` real-capture threshold and added exhaustive tests across all `DefaultCPSSNIPool` + short SNI hosts for DTLS 1.2.
  - Added `ensureUnattendedUpgrades` (`internal/dataplane/audit/d47_pkg.go`) to D-47 host hardening on Debian/Ubuntu (`apt-get`, without unexpected auto-reboots) and surfaced pending kernel upgrade notices (`CandidateKernel`) in `nezia bootstrap` output.

## [1.11.1] - 2026-12-28

### Fixed

- **Loopback vs Fleet mTLS Port Collision & Stale mTLS Leaf SANs (P0-1):**
  - Separated default loopback HTTP bind (`127.0.0.1:8000`) from Fleet mTLS (`:8443`) across `nezia serve`, `nezia bootstrap`, and docs, while automatically resolving legacy `127.0.0.1:8443` vs `:8443` overlaps at startup and in `PUT /api/v1/settings/mtls` (scoping mTLS to `<host_public_ip>:8443` or shifting loopback instead of crash-looping).
  - Updated `buildMTLSSANs` and `detectServerPublicIP` (`internal/platform/httpapi/listener_net.go`) to inspect local OS network interfaces first so regenerated `nezia-fleet-mtls.crt` certificates always carry the promoted host's live IP(s) rather than stale `nodes` rows from a restored backup.
- **`MTLSFirewall` Reconcile Syncs `table inet nezia_input` (P0-2):**
  - Added `audit.RefreshInputNFTIfPresent` (`internal/dataplane/audit/d47_refresh.go`) invoked from `HostApplier` immediately after `relay.SyncMTLSFirewall`, ensuring `meta mark 0x4e5a4d54 accept` is added/removed in existing `table inet nezia_input` without requiring a manual `harden` trigger.
- **Zero-SSH `RebindCP` on Legacy Agents (`< v1.11.0`) & Agent Unit Hygiene (P0-3, P2-6):**
  - Updated `ApplyRebindCP` (`internal/dataplane/runner/rebind_env.go`) to dynamically detect active `EnvironmentFile=` (`/etc/nezia/agent.env` vs legacy `/etc/nezia-agent/agent.env`), fall back to `os.Getenv` for `NEZIA_{CA,CLIENT}_*` (and legacy `NEZIA_AGENT_*` aliases), and update `NEZIA_AGENT_MP_ENDPOINT` when present.
  - Added `ReadWritePaths=-/etc/nezia -/etc/nezia-agent -/etc/nftables.d -/var/lib/nezia-agent` to both `nezia-agent.service` (eliminating first-boot `exit 75` drop-in restarts) and the legacy OTA drop-in, fixed the `RebindCP` restart log message, and removed stale `/usr/local/bin/nezia-agent` duplicates after `/usr/bin/nezia-agent` OTA.
- **Multi-Exit Backbone AWG 3.1+ Parameter Rendering & Independent `table inet nezia_uplink` (P0-4, P1-2):**
  - Fixed `renderUplinkAWGConf` (`internal/dataplane/uplink/keygen.go`) to parse stringified numbers/ranges from `node_interfaces.client_params` (`Jc..S4`, `HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, jittered timers, `I1..I5`) in canonical `vpn.OrderedServerAWGParamKeys()` order and surface parse/bring-up errors into `UplinkStatus.LastError`.
  - Added standalone `table inet nezia_uplink` (`internal/dataplane/uplink/uplink_nft.go`, `/etc/nftables.d/nezia-uplink.nft`) providing masquerade, `meta mark set 0x4e5a`, and TCP MSS clamping for Multi-Exit uplinks even when Mode B Smart Entry is disabled.
- **Amnis ULM Catalog URLs, Safe Adoption of Legacy `table inet brain`, External Conflict Pre-Flight & DNS Bind Hardening (P0-5, P0-6, P1-2, P1-3):**
  - Aligned all 17 built-in & community ULM lists (`internal/core/ulm/catalog.go`) 1:1 with `AmnisProject/amnis/lists/catalog.yaml` (`builtin/<cat>/<file>.list` + `itdog-inside`, `itdog-geoblock`, `refilter-community`, `antifilter-community`) with automatic legacy ID alias migration (`ai`, `instagram`, `facebook`, `ru-gov-bypass`, etc.).
  - Added Safe Adoption in `ApplyBrainNFT` (`internal/dataplane/smartentry/brain_adopt.go`): detects legacy `set vpn_dst` lacking `flags dynamic`, snapshots live IPv4 elements via `nft -j`, atomically recreates `table inet brain`, and restores them; gated `DeleteBrainNFT` on ownership (`/etc/nftables.d/nezia-brain.nft` or `brainActive`) so foreign `table inet brain` is never wiped on disable.
  - Added pre-flight external `nftables` conflict checks (external `input policy drop` without `:5353` and conflicting `dnat :53` rules) in both `ApplyBrainNFT` and `nezia doctor` (`InspectSmartEntryConflicts`).
  - Hardened embedded Go DNS (`dns_listen.go`, `brain_nft.go`) to bind strictly on `127.0.0.1:<port>` + `client_ifaces` IPv4s (never WAN wildcard `*:5353`) and explicitly drop non-loopback/non-client traffic to `:5353` in `table inet brain`.
- **DTLS 1.2 `I1` Audit Parity, SSH Audit Score, CLI & Userspace Footprint (P1-1, P1-4, P2-1..P2-6):**
  - Added `-enrol-local` (default `true`) to `nezia promote-cp` / `nezia backup restore -promote-cp` to automatically re-enrol the local host's `nezia-agent` and auto-`chown` `/var/lib/nezia` to `nezia:nezia` when run as root.
  - Added `nezia service-token <show|ensure|rotate>` for local M2M / AI-agent `X-Service-Token` workflows and allowed raw `content` alongside `url` in `POST /api/v1/tools/ulm-preview`.
  - Extended RFC 6347 DTLS 1.2 `I1` ClientHello (`internal/core/vpn/cps.go`) to `>= 104 B` static hex payload (0 warnings in `nezia doctor` while still fitting single QR), flagged `ssh_password_auth_off: false` in `InspectSystem` so password-auth hosts never score `optimal`, auto-detected `NEZIA_LOOPBACK_ADDR` from `/etc/nezia/serve.env` in `nezia status`, added `backup`/`service-token` to `nezia --help` and `--help` handling to `uplinks`/`smart-entry`/`backup`, improved Day-1 QUIC QR handoff copy, and added SHA-256 prebuilt static `amneziawg-go` release assets (`linux/{amd64,arm64}`) with minimal `gcc make libc6-dev` fallback in `--engine userspace`.

## [1.11.0] - 2026-12-27

### Added

- **Declarative Fleet mTLS (`:8443`) Management (F-01):**
  - Persisted `fleet_mtls_addr` in SQLite (`system_settings`) with env/flag precedence (`--mtls-addr` / `NEZIA_MTLS_ADDR`), exposed via `GET/PUT /api/v1/settings/mtls` with automatic local CP node generation bump (`table inet nezia_mtls` + `nezia_input`) and graceful `EX_TEMPFAIL (75)` restart.
  - Added **Fleet mTLS (:8443)** card (`SettingsMTLS.svelte`) in *Settings → Security* (showing SANs, allowlist IPs, and recommended URL) plus a 1-click **Enable Fleet mTLS (:8443)** CTA directly inside `EnrolNodeModal`.
- **Per-Interface Stealth Source-IP ACLs (F-02):**
  - Added SQLite migration `0006_interface_acl.sql` (`node_interfaces.allowed_sources`, safely preserved across agent adopts), `DesiredState.PortACLs` (ETag `-acl-<hash>`), and `allowed_sources` support in `PATCH /api/v1/nodes/{id}/interfaces/{name}` and `POST /api/v1/nodes/{id}/setup-awg`.
  - Updated `RenderDefaultDenyInputNFT` (`internal/dataplane/audit/d47_acl.go`) to exclude ACL-scoped ports from public `udp/tcp dport` sets (including `collectLocalVPNPorts()`), emit IPv4/IPv6 `ip/ip6 saddr` allow rules, and enforce SSH anti-lockout.
  - Added Stealth ACL badges, CIDR chip editor, and 1-click fleet-node IP quick-pick chips in `NodeMeshPanel.svelte` and `SetupAWGModal.svelte`.
- **Control Plane Promotion & Fail-Closed Zero-SSH Agent Rebind (F-03):**
  - Added `nezia promote-cp` and `nezia backup restore --promote-cp` (`internal/cli/promote.go`) to clear stale `cp_ota_node_id` and rotate only the leaf `nezia-fleet-mtls.{crt,key}` while preserving Root CA (`ca.{crt,key}`).
  - Added `POST /api/v1/nodes/{id}/rebind-cp`, `POST /api/v1/fleet/rebind-cp`, `SettingsRebindCP.svelte`, and fail-closed `ApplyRebindCP` in `nezia-agent` (probes target URL before mutating `agent.env`/`pki/*`, creates `.bak` backups, reports back to the old CP, then restarts via `EX_TEMPFAIL 75`).
  - Unified SSH bootstrap scripts to clean legacy `/etc/nezia-agent/agent.env` and `/usr/bin/nezia-agent` paths.
- **Zero-Trust Multi-Exit Backbone & `table 100` Failover (F-04, ADR-0012):**
  - Implemented `internal/dataplane/uplink` with **On-Host Curve25519 Keygen** (`Table = off`, zero tunnel private keys stored in Control Plane SQLite), `ip rule fwmark 0x10/0x10 lookup 100`, fail-closed `blackhole default metric 100` kill-switch, and a `SO_BINDTODEVICE` + AWG handshake hysteresis watchdog (`auto`/`manual` modes).
  - Added 1-click `POST /api/v1/nodes/{id}/uplinks/link` (reserves Exit IP, auto-updates Exit Stealth ACL with Entry's public IP if active, and registers the `infra` peer on Exit once Entry reports its on-host `PublicKey`), `GET/PUT .../uplinks`, `POST .../uplinks/switch`, `uplink.failover` / `uplink.recovered` Telegram alerts, CLI `nezia uplinks <list|link|switch>`, and `NodeUplinksCard.svelte`.
- **Full Declarative Mode B Smart Entry — Embedded Go DNS Engine & Pure-Go Amnis ULM 2.0 (F-05, ADR-0012):**
  - Built pure-Go `internal/core/ulm` (17-list Amnis catalog parity, 8-format stream normalizer, GitHub blob→raw & anti-SSRF URL validation, zero-allocation reversed-label `RadixEngine` with `RouteBypass` > `RouteVPN` and `PriorityCustom` > `PriorityNormal`).
  - Built zero-external-binary `internal/dataplane/smartentry`: embedded Go UDP/TCP DNS proxy (`:5353` via transparent `nft redirect` from `client_ifaces :53` with zero `systemd-resolved` conflict), split-upstream RFC 8484 DoH / RFC 7858 DoT (`SO_MARK=0x10` for VPN domains, direct WAN for RU/bypass), bounded LRU/TTL + singleflight + RFC 8767 serve-stale cache, optional AAAA filter on VPN domains, synchronous `@vpn_dst` injection with in-memory dedup, offline disk cache `/var/lib/nezia-agent/ulm-cache/`, and non-destructive `table inet brain` (`/etc/nftables.d/nezia-brain.nft`, refreshing `@vpn_cidr` without wiping live `@vpn_dst`).
  - Added REST API (`GET /api/v1/smart-entry/catalog`, `GET/PUT /api/v1/nodes/{id}/smart-entry`, `POST .../sync`, `POST .../probe`, `POST /api/v1/tools/ulm-preview`), CLI `nezia smart-entry <status|enable|sync|lists>`, extended `nezia doctor` Smart Entry / `table 100` / `:5353` diagnostics, and Progressive Disclosure `NodesPage` sub-tabs (`Overview & Audit` / `Networks & Stealth ACL` / `Smart Entry & Uplinks`) with Amnis-aligned `SmartEntryPanel.svelte`.

## [1.10.0] - 2026-12-27

### Added

- **RFC 9000 §14.1 + §7.3 Compliant QUIC Initial `I1` & Neutral SNI Pool (H-01, A-03):**
  - Upgraded `internal/core/vpn/cps_quic.go` to emit full-sized QUIC v1 Initial packets padded with QUIC `PADDING` (`0x00`) frames to random **`1200..1248` bytes** (compliant with RFC 9000 §14.1), adding `ALPN ("h3")`, `psk_key_exchange_modes`, realistic `quic_transport_parameters` (`max_idle_timeout`, `max_udp_payload_size=1472`, `initial_max_data`, stream limits), and a non-zero 8-byte `SCID` matching `initial_source_connection_id` (RFC 9000 §7.3).
  - Replaced the single hardcoded `www.google.com` default SNI with random selection from a neutral global HTTP/3 pool (`cloudflare.com`, `www.microsoft.com`, `www.apple.com`, `cdn.jsdelivr.net`, `www.mozilla.org`), removed Russian domestic domains from WebUI `<datalist>` suggestions, and added `vpn.IsRussianSNI` warnings across API, CLI (`nezia cps-gen`), and WebUI (`CpsGeneratorBar`).
- **Per-Node Randomized AWG 3.1+ Mode A Parameters & Port↔CPS Alignment (H-02, H-04):**
  - Replaced static `Jc=6, Jmin=10, Jmax=50, S1..S4=12` defaults with per-node `crypto/rand` generation (`internal/core/vpn/awg31_params.go`): `Jc ∈ [4,8]`, `Jmin ∈ [16,64]`, `Jmax ∈ [160,640]`, `S1=S2=S3=S4 ∈ [16,56]`, `ContentPaddingAddition = 0-<32..64>`, auto-generated `I2`–`I5`, and jittered timers, rendered from a single source of truth (`awg31_conf.go`) and mirrored into Day-1 `Admin-1` configs (`vpn.AWGParamsFromPlan`).
  - Allowed `UDP 443` alongside `1024–65535` across `BuildAWG31Plan`, CLI `nezia bootstrap`, turnkey SSH (`applyBootstrapTurnkey`), WebUI modals (`SetupAWGModal`, `EnrolNodeModal`, `LegacyUpgradeModal`), and `nezia-helper`; auto-aligns `I1` to **QUIC (1200–1248 B)** on `UDP 443` and **DTLS 1.2** on random high ports (`30000–60000`).
- **Anti-Probing Neutral PKI, Privilege-Separated `:8443` `nezia_mtls` Allowlist & Public `:443` Stealth (H-03, A-01, A-02):**
  - Removed `"Nezia"` brand strings from newly issued X.509 CA, server, and client certificates (`O="Internal Services"`, `CN="Root CA <hex6>"`, `CN="node-<hex6>"`, `CN="agent-<hex6>"`) while preserving full backward compatibility with existing certificates on disk; added public IP / `PublicDomain` SAN population for wildcard `:8443` binds.
  - Added privilege-separated `table inet nezia_mtls` (`priority -100`, `meta mark set 0x4e5a4d54`, persisted in `/etc/nftables.d/nezia-mtls.nft`) reconciled by the local Control Plane `nezia-agent` from `DesiredState.MTLSFirewall`, with automatic pre-enrolment IP admission during `enrol-ssh` / SSH bootstrap and ETag content-hashing for `MTLSFirewall` and `MeshPolicy`.
  - Hardened `public_sub_only=true` on `:443` (`TLS 1.3`, strict route whitelist for `/sub/{token}(/conf)?` and `/invite/{code}`, removed `/health` & `/api/v1/health` from public exposure, blocked SPA fallback on `/sub/` and `/invite/`, unified stealth `404` without brand/SVG/JSON oracles, closed reverse-proxy/CGNAT bypass and `:80` open redirect).
- **Persistent D-47 Hardening, Fail-Closed Default-Deny Input, SSH `nftables`/`ssh.socket` & Mesh/Relay `policy drop` Safety (H-05, H-06, H-07, H-08):**
  - Extended `table inet nezia_d47` with `chain forward` (`priority -150`, `ip hdrlength != 5 drop`), persisted all Nezia nftables tables in `/etc/nftables.d/nezia-*.nft` with `nezia-nftables.service` boot restore and `After=nftables.service` in `nezia-agent.service`, added sysctl baseline + `journald` `SystemMaxUse=200M`, and added fail-closed `table inet nezia_input` (`policy drop`) on clean non-Docker VDS hosts preserving all active SSH ports, `readonly` AWG/WG interfaces, relays, VPN interfaces, and `nezia_mtls` marks.
  - Upgraded Zero-SSH OpenSSH hardening (`00-nezia-hardening.conf` winning over `50-cloud-init.conf`, Debian 13 `ssh.socket` drop-in sync, `backend = systemd` + `banaction = nftables-multiport` in Fail2Ban, fail-closed `nftables`/`UFW` port sync executed **before** `sshd` reload).
  - Set `MTU = 1340` across server, client (`DefaultClientMTU`), and Docker `nezia-awg`, persisted `net.ipv4.ip_forward=1`, switched AWG `PostUp`/`PostDown` to native `nftables` with bidirectional TCP MSS clamping (`rt mtu`) and `0x4e5a` mark integration with external `forward policy drop` chains (`nezia_mesh` and `nezia_relay` updated identically, fixing `ip6` chain filtering and unmanaged `nezia-relay.service` boot persistence).
- **Pinned Supply Chain, HTTP/TLS Hygiene & Expanded `nezia doctor` / WebUI Audit (H-09, H-10):**
  - Pinned upstream `amneziawg-tools` (`v3.1.20260812`), `amneziawg-linux-kernel-module` (`v3.1.20261113`), `amneziawg-go` (`v3.1.20261221`), and `go1.27.5` tarballs with fail-closed SHA-256 verification (env-overridable), enforced HTTPS-only `--proto '=https' --tlsv1.2` across `install.sh` and SSH bootstrap.
  - Added `ReadTimeout`, `MaxHeaderBytes` (`1 MiB`), `WriteTimeout` on non-SSE listeners (`agent-unix`, `fleet-mtls`, `public-acme-http`), bounded `rateLimiter` eviction, cloud-metadata SSRF blocking in S3 backup client, and `update_check_enabled=false` enforcement in `runReleaseNotifier` with a neutral `User-Agent`.
  - Extended `nezia doctor`, `audit.LintAWGInterface`, `SystemAudit.CriticalIssues`, and `NodeTelemetryCard.svelte` to surface exposed `:8443` (**CRITICAL**), short QUIC `I1` (< 1200 B), missing `ContentPaddingAddition`, legacy static AWG 3.1 defaults, and `nezia_mesh` vs external `forward policy drop` conflicts.

### Fixed

- **Adopt & Protocol Sync (`adopt_params_client.go`, `reissue.go`, `routes_updates.go`):** fixed `MTU`/`DNS`/`FwMark` in server `.conf` files causing `SanitizeExtraParams` to silently drop all `extra_params`, synchronized `PATCH /protocol` and disk updates between `node.AWGClientParams` and `node_interfaces.ClientParams`, switched `ReissuePeer` to `resolveAWGParams`, and preserved `cp-ota` / `CPInstanceID` on `awg_setup` re-registration.
- **WebUI & Relay Polish:** fixed emergency jump command port (`127.0.0.1:8000` → `127.0.0.1:8443` in `SettingsSecurity.svelte`), replaced default WireGuard port `51820` in `RelayModal.svelte`, ensured removing the last relay on an `entry` node cleans `nezia_relay`, and fixed case-insensitive `[peer]` parsing in `awg/reconcile.go`.

## [1.9.1] - 2026-12-27

### Added

- **Unified E2 PWA App Icons & Adaptive `LogoMark` (`iOS` / `Android` / `Desktop`):**
  - Added complete PNG PWA icon set in the shared engraved E2 industrial style (`icon-512.png`, seamless safe-zone `icon-maskable-512.png`, `icon-192.png`, `apple-touch-icon.png`, `favicon-32.png`) while preserving the classic crisp 2D gold shield `N` vector (`favicon.svg`) for browser tabs and compact `< 48px` chrome.
  - Updated `manifest.webmanifest` (`id`, `scope`, `launch_handler`, `any` + `maskable` icons), `web/index.html` (`apple-touch-icon`, `apple-mobile-web-app-title`, light/dark `theme-color`), Service Worker (`nezia-shell-v3`, NetworkOnly for `/invite/`), and explicit `.webmanifest` / `.svg` MIME headers in `spa.go`.
  - Added `LogoMark.svelte` rendering crisp 2D shield SVG below `48px` and the high-detail E2 PNG at `>= 48px`.
- **Redesigned Auth, Splash, Shell & Public SSR Pages:**
  - Updated `LoginPage.svelte` and `SetupPage.svelte` with a centered `112px`/`104px` Hero brand header above the card, top-right theme (`Dark / Light / Auto`) and language (`RU / EN`) controls, password visibility toggle (`eye` / `eye-off`), and clean license/setup hints.
  - Replaced the plain `Loading Nezia...` text in `App.svelte` with a branded `72px` Splash screen and unified sidebar/mobile headers in `AppShell.svelte`.
  - Branded zero-exposure SSR pages (`/sub/<token>` and `/invite/<code>`) with an inline 2D Nezia shield header and embedded data-URI favicon (zero external asset requests).

## [1.9.0] - 2026-12-26

### Added

- **Built-In Offline RFC CPS `I1` Generator & Conflict-Free Random AWG UDP Ports (`30000–60000`):**
  - Added pure-Go stdlib CPS generator (`internal/core/vpn/cps.go`, `cps_quic.go`) producing RFC-valid `quic` (RFC 9000/9001 QUIC v1 Initial with HKDF-SHA256 + AES-128-GCM + Header Protection and real TLS 1.3 ClientHello/SNI), `dtls` (RFC 6347), `dns` (RFC 1035), and `stun` (RFC 5389) signatures offline without external links.
  - Exposed everywhere: `POST /api/v1/tools/cps-generate`, CLI `nezia cps-gen [--preset quic|dtls|dns|stun] [--sni host] [--json]`, and WebUI `CpsGeneratorBar.svelte` embedded in `SetupAWGModal`, `LegacyUpgradeModal`, `EnrolNodeModal`, and *Settings → Updates & Protocol* (removing the last external GitHub links from `web/src`).
  - Added `vpn.RandomAWGPort` (`crypto/rand` in `30000–60000` excluding occupied ports) with a `🎲` reroll button in WebUI modals, eliminating the hardcoded `44820` default.
- **Dual-Engine `setup_awg` (`Userspace amneziawg-go` vs `Kernel DKMS` + Explicit Kernel Upgrade & Reboot):**
  - Extended `SystemAudit` and SSH Probe with `kernel_headers_available`, `running_kernel`, and `candidate_kernel` detection.
  - Added instant `userspace` (`amneziawg-go` 3.1+ with systemd `WG_QUICK_USERSPACE_IMPLEMENTATION=amneziawg-go` drop-in, zero kernel headers, zero reboot) alongside `kernel` DKMS with explicit user-confirmed kernel upgrade + reboot (`exit 76` `NEZIA_REBOOT_REQUIRED`, reporting before reboot and resuming DKMS automatically after booting the new kernel).
  - Persisted failed AWG setup details in `awg_setup_err:<nodeID>` (surfaced on `NodesPage` / `NodeActionBanner`) so subsequent 30s heartbeats never silently mask failures.
- **Unified Bilingual RU/EN Interactive CLI Installer & Zero-`ssh -L` Day-1 Handoff:**
  - Updated `deploy/bootstrap/install.sh` for minimal Debian images without `curl` or `sudo` (`wget -qO- ... | bash`) with automatic `/dev/tty` stdin reattachment when piped.
  - Rebuilt `nezia bootstrap` with a fast local host probe, plain-language RU/EN role & RU↔NL bridge guidance (`standalone` / `exit` / `entry` / `relay`), full mode matrix (`Nezia Lite Docker`, `Host Safe-Merge`, `Userspace`, `Kernel DKMS`, `Agent-Only`), full CLI flag parity (`--role`, `--engine`, `--safe-merge`, `--setup-awg`, `--port`, `--i1`, `--harden`, `--upgrade-kernel`, `--admin-user`, `--admin-pass`, `--agent-only`, `--cp-url`, `--token`, `--lang`, `--non-interactive`), and terminal Day-1 handoff with `vpn://` + ASCII QR, WebUI HTTPS URL + ASCII QR, real IP/SSH port from `$SSH_CONNECTION`, and explicit VPN-first guidance for `Nezia Lite` / `Safe-Merge`.
- **Agent OTA Telegram Alerts (`agent.upgraded` / `agent.upgrade_failed`):**
  - `fleet.Service` now emits `agent.upgraded` and `agent.upgrade_failed` events to `plugins.Bus`, delivered to admin Telegram chats with per-node cooldowns and inline *Server* / *Updates* buttons.

### Fixed

- **Eliminated Spurious Red `Failed` Toast During Control Plane OTA:** background SSE refreshes and polling in `SettingsUpdates`, `DashboardPage`, `NodesPage`, and `InboxPage` now run silently (`silent=true`), preventing false error toasts during the expected `systemctl restart nezia.service` window.
- **Resilient Deferred VPN-First HTTPS Bind (`waitVPNFirstListener`):** `nezia serve` now waits in the background when `NEZIA_VPN_ADDR` (e.g. `10.8.1.1:443`) is not yet present on boot or during post-reboot DKMS compilation, binding automatically as soon as the VPN interface comes up instead of crash-looping.

## [1.8.0] - 2026-12-26

### Added

- **Full Invite System (Telegram Deep-Links & Public `/invite/<code>` Pages):**
  - Added SQLite schema (`0005_invites.sql`: `invites` & `invite_redemptions`), `store.InviteStore` with atomic `BEGIN IMMEDIATE` slot claiming (`TryClaimInviteSlot` + automatic rollback on provisioning error), and `fleet.Service.{CreateInvite,RedeemInvite}` with idempotent per-user re-redemption.
  - Added Admin REST API (`/api/v1/invites`, `/api/v1/invites/{id}/redemptions`, `/api/v1/invites/{id}/revoke`, `DELETE /api/v1/invites/{id}`) and public rate-limited `noindex` claim flow (`GET /invite/{code}` & `POST /invite/{code}` redirecting `303` to `/sub/<token>`, also permitted in `public_sub_only` Zero-Exposure mode alongside `/sub/*`).
  - Added 1-click Telegram deep-link redemption (`/start inv_<code>`) that immediately provisions a peer, issues an initial `/sub` link when a public domain is configured, opens the config delivery card, and notifies admins (`invite.redeemed`), plus an **Invites** management panel in both WebUI (*Users → Invites* tab with quick presets, 1-click copy for Telegram & Web links, and redemption history) and Telegram Bot (`🎟 Invites`).
- **Explicit `Admin ↔ Client` Mode Switch & Inline Peer Editing in Telegram Bot:**
  - Redesigned the admin `ReplyKeyboardMarkup` into a clear 3×2 layout (*Peers*, *Users*, *Invites*, *Servers*, *Panel*, *Client Mode*) with an explicit **Client Mode ↔ Admin Mode** toggle button that switches the persistent keyboard cleanly (appending a *Admin Mode* return button to the client keyboard for admins) while preserving all legacy button labels as aliases.
  - Added inline peer rename (`✏️ Rename`) and role cycling (`standard` / `router` / `infra`) directly from the Telegram Bot peer card.
- **Complete, Safe WebUI & REST CRUD for Users, Peers, and Nodes:**
  - Added `PATCH /api/v1/users/{id}` (`username`, `first_name`, `telegram_id`, `max_configs`, `language`, `is_admin`) and `UserDrawer.svelte` displaying a user's peers, 1-click **New Config** for that user, profile/limit/role editor, personal API key rotation, and 2-step delete confirmation showing affected peer count; added optional `Telegram ID` and `Max Configs` fields to user creation.
  - Enhanced `CreatePeerModal` (owner picker with Telegram IDs, optional **Send via Telegram** delivery via `notify_telegram`, `7d/30d/90d/365d` expiry presets), `PeerDrawer` (unified Save form with `expires_at` date picker, `+30d` extend button, and 2-step delete confirmation), and `DashboardPage` (quick row copy/pause actions and `<7d` expiring badge).
  - Extended `PATCH /api/v1/nodes/{id}` to support safe node renaming (with uniqueness check) and added `EditNodeModal.svelte` (*Configure* button on `NodesPage` for name, endpoint, poll interval, `active`/`draining`, and `Safe-Merge`), plus inline confirmation before deleting L4 relays.

### Changed

- **Redesigned VPN Client Apps Catalog (Zero GitHub Links, Verified Official Stores & Amnezia Mirror):**
  - Replaced all `github.com` download links across `internal/core/vpn/clients.go`, WebUI `ClientAppsModal` (reorganized into platform tabs: **iPhone / iPad**, **Android**, **Windows / macOS / Linux**, **Router**), public `/sub/{token}` HTML pages, and Telegram Bot `/apps` with verified store URLs (DefaultVPN iOS App Store `id6744725017`, AmneziaVPN Google Play & official Google Cloud Storage mirror `storage.googleapis.com/amnezia/amnezia.org?m-path=/ru/downloads` / `/en/downloads`, AmneziaWG App Store & Google Play).

### Fixed

- **WebUI Inbox Request Approval Now Provisions Peers:** fixed `PATCH /api/v1/requests/{id}` only updating request status in SQLite without creating a peer; approving a request from WebUI *Inbox* now calls `fleet.ProvisionPeer` (with optional `node_id` picker), persists `peer_id`, delivers the config to Telegram when linked, displays real `@username`/names instead of truncated UUIDs, and supports optional rejection reasons.

## [1.7.1] - 2026-12-26

### Fixed

- **Persisted VPN-First & Fleet mTLS Server Leaf Certificates (`pki.EnsureServerCert`):** `nezia serve` now persists and reuses leaf TLS certificates (`nezia-vpn.{crt,key}`, `nezia-fleet-mtls.{crt,key}`) in `/var/lib/nezia/pki/` across restarts (re-issuing only when SANs/CA change or <30 days remain). Browser trust for self-signed VPN-First HTTPS (`https://<vpn-ip>`) now survives Control Plane OTA restarts so WebUI auto-reloads cleanly without `tls: unknown certificate` polling stalls.
- **Control Plane OTA Completion Telegram Alert (`cp.upgraded`) & WebUI Reload Fallback:** `fleet.ReconcileCompletedCPUpgrade` now emits a `cp.upgraded` bus event delivered to admin Telegram chats immediately after the upgraded Control Plane starts (with race-free synchronous bus subscription in `tgbot.Manager.Start`), and `SettingsUpdates` surfaces an explicit **Reload Page** action if background polling hits repeated TLS/network errors during restart.

## [1.7.0] - 2026-12-26

### Added

- **Telegram Bot 2.0 (Persistent Navigation, Bot API 9.4 Styling & Full Admin Parity):**
  - Added persistent role-aware `ReplyKeyboardMarkup` (`resize_keyboard`, `is_persistent`, single primary CTA, zero danger buttons): compact 2×2 user keyboard (*My Configs*, *Request VPN*, *VPN Apps*, *Support*) and 3×2 admin keyboard (*My Configs*, *All Peers*, *Servers*, *Users*, *Inbox*, *Admin*) tailored for both single-server and multi-node fleets, with emergency-exit priority that aborts any active FSM step when a menu button is tapped.
  - Added startup `setMyCommands` profile sync (minimal `/start` and `/lang` slash menu) plus `deleteMyCommands` cleanup on admin chat scopes to purge legacy cached command menus while preserving all legacy slash commands as aliases.
  - Upgraded inline navigation to in-place `editMessageText` cards, native toast confirmations (`answerCallbackQuery`), Bot API 9.4 semantic button styles (`primary` / `success` / `danger`), 1-tap `CopyText` buttons for `/sub` URLs and `amnis` CLI commands (with safe 256-char length guarding and tap-to-copy fallback for long `vpn://` keys), localized relative timestamps, and 60s anti-spam cooldowns on user requests and tickets.
  - Added full admin WebUI parity in Telegram: live dashboard summary (online peers, monthly traffic excluding `infra`, Top-5 consumers), **Users** management (monthly traffic, config limits, admin role toggle), peer filters (`All` / `Online` / `Paused` / `Infra` / per-node) with pagination, full peer creation wizard (Server → Interface → Device Type → Full/Split tunnel → Name), peer transfer by `@username`, Telegram ID, or user picker, compact **Inbox**, **Updates** view with **1-Click Control Plane OTA** (also attached to `update.available` alerts) and **Upgrade All Agents**, **Upload to S3 Now** alongside Telegram backups, and `backup.s3_failed` failure alerts.
  - Added `TestBotIdentityContract` enforcing reply keyboard, command menu, locale parity, and canonical emoji invariants.
- **Safe Node Deletion Protection (WebUI & HTTP API):**
  - `GET /api/v1/nodes` now reports `is_control_plane` and `peer_count` per node; `DELETE /api/v1/nodes/{id}` now rejects deleting the active primary Control Plane node (`cp_ota_node_id`) with `409 Conflict` and records an audit entry on allowed deletions.
  - WebUI `NodesPage` now marks the primary Control Plane node with a protected badge (disabling its delete button) and replaces instant 1-click deletion for all other nodes with a confirmation modal showing affected peer/relay counts and requiring typing the exact node name.

### Fixed

- **Non-Destructive `/sub` Inspection in Telegram Bot:** viewing peer details in `/configs` no longer calls `delivery.IssueOrRotate` automatically (preventing accidental invalidation of active `/sub` links synced by Amnis routers); users now see active link status and explicitly issue or confirm-rotate `/sub` links, refresh stale configs without rotating keys, and choose L4 Relay routes when downloading `.conf` files.
- **Admin Empty Configs Menu & Callback Safety:** fixed `showUserConfigs` dropping admin menu access when an admin had 0 personal peers, and ensured all multi-UUID Telegram callbacks remain strictly within Telegram's 64-byte `callback_data` limit.

## [1.6.2] - 2026-12-26

### Fixed

- **Strict Local Host Verification for 1-Click Control Plane OTA (`cp_instance_id`):** `nezia serve` now writes an ephemeral 128-bit runtime instance token to `/run/nezia/cp.id`, which the local `nezia-agent` presents in `/agent/v1/register` and `/agent/v1/report` (only while `nezia.service` is active). The Control Plane accepts `cp-ota` strictly on constant-time token match, preventing any remote node with an old or separate `nezia.service` file from ever claiming Control Plane OTA.
- **Agent Systemd Capabilities (`CapabilityBoundingSet=~`):** fixed `nezia-ota.conf` drop-in syntax (`CapabilityBoundingSet=` followed by `CapabilityBoundingSet=~`) so systemd grants full dataplane capabilities instead of clearing them to empty, fixing `swapon: Operation not permitted` and `apt-get install fail2ban` permission errors on upgraded legacy agents.

### Changed

- **Clean Human-Readable Release Notes in WebUI & GitHub Releases:** GoReleaser now publishes curated `CHANGELOG.md` sections instead of raw commit hashes, and the Control Plane update checker strips leading git SHA hashes and `Merge pull request` noise for older releases.

## [1.6.1] - 2026-12-26

### Fixed

- **Stale OTA Error Auto-Clearing:** registering a newer `nezia-agent` version (including after a manual SSH upgrade) or reaching the latest Control Plane version now automatically clears any previous `agent_upgrade_error` / `cp_upgrade_err` banner in *Settings → Updates & Protocol*.
- **OTA Download Timeout on Throttled Links:** raised release archive HTTP download timeout from `45s`/`60s` to `5m` (with fast `15s` TLS handshake and `30s` response-header timeouts) across both pull-only `runner.SelfUpdate` and CLI `nezia update`, preventing `context deadline exceeded` errors on throttled links to GitHub CDN.

### Changed

- **Frontend Tooling Refresh:** updated Svelte (`5.63.0`), Vite (`8.4.5`), `svelte-check` (`4.8.2`), and `@sveltejs/vite-plugin-svelte` (`7.4.0`).

## [1.6.0] - 2026-12-26

### Added

- **1-Click Control Plane OTA via Local Privileged Agent (`POST /api/v1/system/updates/upgrade-control-plane`):**
  - Local `nezia-agent` instances running alongside `nezia.service` automatically advertise the `cp-ota` capability during `/agent/v1/register`.
  - Admins can now trigger Control Plane upgrades directly from WebUI *Settings → Updates & Protocol* without SSH (`DesiredState.target_cp_version`). The local agent downloads the official GitHub Release archive, validates SHA-256 against `checksums.txt` (fail-closed), runs a `version` self-check, atomically swaps `/usr/local/bin/nezia` with `.bak` rollback, posts its completion report **before** restarting `nezia.service`, and the WebUI automatically reconnects once the upgraded Control Plane is live.
- **S3-Compatible Off-Site Backup Target (AWS S3 / Cloudflare R2 / MinIO / Backblaze B2 / Yandex Object Storage):**
  - Added a zero-dependency pure-Go AWS Signature Version 4 (SigV4) S3 client (`internal/platform/backup/s3.go`) supporting `PutObject`, `ListObjectsV2`, `DeleteObject`, `path-style` and virtual-host addressing, and automatic retention pruning (`keep_last`).
  - Added an autonomous background S3 backup scheduler (`off` / `daily` / `weekly`, independent of Telegram Bot), `AES-256-GCM` sealed storage for `s3_backup_secret_key` and `s3_backup_passphrase`, REST endpoints (`GET/PUT /api/v1/maintenance/s3`, `POST /api/v1/maintenance/s3/{test,upload}`), and a dedicated **S3 Off-Site Backups** card in WebUI *Settings → Maintenance*.

### Changed

- **Svelte 5.62 Zero-Warning Cleanup:** migrated all 86 legacy `class:` directives and `{@const}` template tags across 22 Svelte components to Svelte 5.62 `class={[...]}` and `{const x = $derived(...)}` syntax (`svelte-check`: **0 errors, 0 warnings**).

### Fixed

- **Remote Agent Binary Path Consistency (`install.sh --agent-only`):** `deploy/bootstrap/install.sh` now detects existing `/usr/bin/nezia-agent` package installs (or systemd `ExecStart=/usr/bin/nezia-agent`) and keeps `/usr/bin/nezia-agent` synchronized alongside `/usr/local/bin/nezia-agent` to prevent dual-version drift on legacy hosts.

## [1.5.1] - 2026-12-25

### Fixed

- **Self-Healing Agent Systemd Drop-In on Startup:** `nezia-agent` (`runner.Run`) now refreshes `/etc/systemd/system/nezia-agent.service.d/nezia-ota.conf` and restarts cleanly on startup (not only during `SelfUpdate`), automatically healing nodes upgraded from pre-`v1.5.0` agents whose legacy unit files retained `NoNewPrivileges=yes`, `ProtectHome=yes`, or narrow `CapabilityBoundingSet`.
- **Transparent D-47 Error Reporting (`swap` & `fail2ban`):** extracted D-47 host hardening into `internal/dataplane/audit/d47.go` and replaced silent skips with explicit `swap:err(...)` / `fail2ban:err(...)` tokens in `provisioning_results` so `NodeActionBanner` surfaces exact causes if low-RAM swap or Fail2Ban setup fails.

## [1.5.0] - 2026-12-25

### Added

- **Zero-SSH OpenSSH Hardening from WebUI (`POST /api/v1/nodes/{id}/harden-ssh`):**
  - `nezia-agent` now counts valid OpenSSH public keys in `/root/.ssh/authorized_keys` (`ssh_authorized_keys_count` in `SystemAudit`) and executes pull-only `DesiredState.harden_ssh` with fail-closed `sshd -t` validation and automatic rollback.
  - Password authentication is **never** disabled unless at least one valid root SSH public key is already present or supplied in the same request; optional SSH port changes automatically sync Fail2Ban and active UFW rules before reloading `sshd`.
  - WebUI `NodeTelemetryCard` adds a contextual **"Configure →"** button inline on the *SSH Key-Only* security chip opening `HardenSSHModal` with live progress via `NodeActionBanner`.
- **Real Fleet Offline/Online Watchdog & Edge-Triggered Telegram Alerts:**
  - Added a background `fleet.Service.RunWatchdog` ticker (30s interval, `max(3*poll + 30s, 120s)` threshold) that transitions silent active nodes to `offline` and publishes `node.offline`, while subsequent heartbeats reliably recover to `active` and emit `node.online`.
  - Added edge-triggered `node.reconcile_error` → `node.reconcile_recovered` and `node.audit_warn` transitions, plus a 6-hour background release notifier (`update.available`) deduplicated via `last_notified_release`.
  - Telegram bot (`tgbot/alerts.go`) now delivers red/green edge-triggered alerts for offline/online, reconcile error/recovery, audit degradation, and new Nezia releases.
- **1-Click Turnkey Node Onboarding (`POST /api/v1/nodes/ssh/bootstrap` & `EnrolNodeModal`):**
  - Added a single turnkey toggle on Step 2 of the SSH onboarding wizard (`auto_harden`, `auto_setup_awg`, optional `target_exit_node_id` for L4 Relay nodes) so fresh VDS nodes automatically apply D-47 hardening (BBR, CVE, Swap, Fail2Ban) and deploy AmneziaWG 3.1+ Mode A right after agent enrolment, while collapsing prefilled Control Plane URLs into a clean details drawer.
- **Multi-Interface Management Modes & Native Roam / Home LAN Mesh (`table inet nezia_mesh`):**
  - `nezia-agent` now discovers both `/etc/amnezia/amneziawg/*.conf` and third-party `/etc/wireguard/*.conf` interfaces. Every interface stores full per-interface client parameters plus an explicit management mode (`managed` / `safe_merge` / `readonly`, editable via `PATCH /api/v1/nodes/{id}/interfaces/{name}`) and network role (`vpn` / `home` / `roam` / `infra`). Read-only interfaces (default for `/etc/wireguard/*.conf` and `proxy`/`infra` networks) are monitored without ever modifying their configs.
  - Added declarative Roam / Home LAN mesh policies (`GET/PUT /api/v1/nodes/{id}/mesh`, `DesiredState.mesh_policy`) reconciled into an isolated `table inet nezia_mesh` (P2P client-to-client forwarding, cross-interface CIDR bridges such as `awg-roam -> awg-home 192.168.1.0/24`, and TCP MSS clamping) without touching Docker or custom firewall tables.
  - WebUI `NodeMeshPanel` uses progressive disclosure (visible only on multi-interface or Home LAN nodes with 1-click routed CIDR hints), and `CreatePeerModal` supports interface selection plus **Full Internet VPN** vs **Split Roam / Home LAN** (`tunnel_mode: "split"`).
- **Telegram Bot Admin Parity, QR Codes, Amnis CLI & Scheduled Encrypted Backups:**
  - Clickable admin fleet cards (`adm:node:view:*`) now display live RAM/Disk/uptime/audit telemetry with safe quick actions (**Sync**, **Harden**, **Upgrade Agent**).
  - Admin peer panel adds pagination, search, direct peer creation, **Pause/Enable**, **Rotate Keys**, and 2-step confirmed **Delete**; multi-node fleets also prompt admins to pick the target node when approving VPN requests.
  - User `/configs` now generates scannable 512×512 PNG QR codes (`cfg:qr:*`) and displays ready-to-paste **Amnis Router CLI** commands (`amnis vpn add` / `amnis route add`) for router peers.
  - Added on-demand (`/backup` & admin menu button) and scheduled (`daily` / `weekly`) full Control Plane backups (`SQLite + master.key + mTLS PKI`, encrypted with Argon2id + AES-256-GCM via `telegram_backup_passphrase` configurable in *Settings → Telegram Bot*) delivered straight to admin chats.

### Fixed

- **Dataplane Agent Systemd Capabilities & OTA Unit Migration:** removed overly restrictive `NoNewPrivileges=yes`, `ProtectHome=yes`, and narrow `CapabilityBoundingSet` from `nezia-agent.service` (keeping `nezia.service` strictly unprivileged per ADR-0011) so `swapon`, `apt-get install fail2ban`, `dkms`/`modprobe`, and `/root/.ssh/authorized_keys` inspection succeed cleanly. Agent OTA (`SelfUpdate`) also auto-refreshes `/etc/systemd/system/nezia-agent.service.d/nezia-ota.conf` to heal legacy nodes on upgrade.

## [1.4.1] - 2026-12-25

### Fixed

- **Failed Agent OTA Recovery & Error Visibility:** when an agent reports an `agent self-update:` error (for example, `read-only file system` on legacy `ProtectSystem=full` systemd units), `fleet.Service.HandleReport` now clears the pending `agent_upgrade` flag immediately, records `agent_upgrade_error` for inline display in *Settings → Updates & Protocol* (with a systemd `ReadWritePaths` hint), and emits `node.reconcile_error` instead of a false `node.offline` alert.

## [1.4.0] - 2026-12-25

### Added

- **Zero-SSH Pull-Only AmneziaWG 3.1+ Deployment (`POST /api/v1/nodes/{id}/setup-awg`):**
  - Clean fleet nodes without active VPN interfaces now display a prominent **"Deploy AmneziaWG 3.1+"** call-to-action right on the node card (plus a `+ AWG 3.1+` toolbar button) opening `SetupAWGModal` with interface/port/subnet/I1 CPS controls.
  - `nezia-agent` (`>= v1.4.0`) pulls `DesiredState.setup_awg`, streams live progress back to `NodeActionBanner`, auto-creates a 1 GB swapfile on low-RAM (`<= 1.5 GB`) hosts prior to DKMS compilation, generates the server private key strictly on the VDS, and immediately re-registers the new AWG 3.1+ Mode A interface without SSH (with an optional SSH script fallback).
- **Complete D-47 Host Hardening (`ApplyBaselineD47`):** pressing **Harden Server** now also persists sysctl settings to `/etc/sysctl.d/99-nezia-d47.conf`, automatically configures a 1 GB `/swapfile` on low-RAM (`<= 1 GB`) hosts with sufficient disk space, and installs/enables `fail2ban` (while keeping SSH key-only auth manual to avoid locking out operators).

## [1.3.0] - 2026-12-25

### Added

- **1-Click Pull-Only Fleet Agent OTA Upgrades (`POST /api/v1/nodes/{id}/upgrade-agent`):**
  - Control Plane queues target release versions per node via `DesiredState.target_agent_version` (zero SQLite schema migrations, cleared automatically once the upgraded agent re-registers).
  - `nezia-agent` (and unified `nezia agent`) verifies `checksums.txt` SHA-256 (fail-closed) against official GitHub Releases, runs a `version` self-check, atomically replaces its binary with rollback protection, reports completion over `/agent/v1/report`, and restarts cleanly via systemd (`EX_TEMPFAIL`).
  - WebUI *Settings → Updates & Protocol* adds 1-click **Upgrade** and **Upgrade All** actions with live SSE progress badges (`node.registered` / `node.report`) for OTA-capable agents (`>= v1.3.0`), plus an accurate remote `--agent-only` SSH fallback command for pre-`v1.3.0` agents.

## [1.2.2] - 2026-12-25

### Added

- **Live Operation Progress & Auto-Refresh on Nodes Page:** `NodesPage` now subscribes to live SSE `node.report` / `node.online` / `node.offline` events (with a 4s fallback poll during active generation sync) and renders a real-time `NodeActionBanner` showing a progress bar, elapsed timer, target revision, and human-readable applied checks (`TCP BBR`, `FQ qdisc`, `IP Forwarding`, `nftables CVE-2026-98432`) or agent error details upon completion.
- **Agent Reconcile Event Persistence:** `fleet.Service.HandleReport` now ingests `provisioning_results` into `fleet_events` (`node_reconcile` / `node_reconcile_error`) and surfaces summaries over SSE; `POST /api/v1/nodes/{id}/harden` logs `harden_queued`.
- **Automatic Fleet mTLS URL & SSH Install Progress:** `GET /api/v1/nodes` returns `default_agent_url` (derived from `MTLSAddr` or public ACME domain), automatically prefilling the SSH enrolment modal with mTLS guidance, private-IP warnings, and a live install progress banner with elapsed timer.

## [1.2.1] - 2026-12-25

### Fixed

- **Web UI & CLI Remote SSH Node Bootstrap (`+ Add Node` / `nezia enrol-ssh`):**
  - Replaced fragile `curl ... | bash` remote pipelines with a POSIX `set -eu` bootstrap script that automatically installs `curl` + `ca-certificates` (`apt-get`/`dnf`/`apk`, plus `bash` on Alpine) on minimal hosts, downloads `install.sh` to a temporary file before execution, and restarts `nezia-agent.service`.
  - Fixed missing `/etc/systemd/system/nezia-agent.service` creation during Web UI SSH enrolment (`POST /api/v1/nodes/ssh/bootstrap`) and removed the local-only `SupplementaryGroups=nezia` / `After=nezia.service` dependency from remote agent units (preventing `status=216/GROUP` on clean VDS hosts).
  - Added automatic Fleet mTLS client certificate provisioning (`ca.crt`, `agent.crt`, `agent.key` streamed via stdin to `/etc/nezia/pki/` with `umask 077` and wired into `agent.env`) for internal/mTLS HTTPS endpoints while preserving system CA verification for public Let's Encrypt `:443` domains.
  - Increased remote SSH bootstrap timeouts to `180s` to accommodate package installation on fresh VDS hosts.

## [1.2.0] - 2026-12-20

### Added

- **Zero-SSH Domain & Auto-HTTPS Wizard (Let's Encrypt):** new *Settings → General → Domain & Auto-HTTPS* panel (`GET /api/v1/settings/domain`, `POST /api/v1/settings/domain/{check,apply}`) with live DNS A-record validation, PSL-listed free domain guidance (`deSEC *.dedyn.io`, `DuckDNS *.duckdns.org`, rate-limit warnings for `nip.io`/`sslip.io`), Let's Encrypt certificate expiry inspection, automatic `public_base_url` sync, optional `:80` ACME HTTP-01 + HTTP→HTTPS redirect alongside `:443` TLS-ALPN-01, and graceful self-restart (`EX_TEMPFAIL` for systemd `Restart=on-failure`) without manual `/etc/nezia/serve.env` edits.
- **Public `/sub/*`-Only Mode (`public_sub_only`):** optional Zero-Exposure guard on the public `:443` listener allowing internet clients to open `/sub/<token>` over trusted Let's Encrypt HTTPS while restricting the Admin WebUI & `/api/v1/*` strictly to private/VPN/loopback addresses.

### Fixed

- **Host Security Audit (`SSH Key-Only Access` & Port):** `nezia-agent` now inspects the effective OpenSSH configuration via `sshd -T` (with `/etc/ssh/sshd_config.d/*.conf` + `/etc/ssh/sshd_config` fallback), accurately reporting both the real listening SSH port and key-only status (`PasswordAuthentication no` + `KbdInteractiveAuthentication no`; port `22` is treated as valid).

## [1.1.1] - 2026-12-20

### Fixed

- **False "Config outdated" (`ConfigStale`) on Migrated, Adopted & Multi-Interface Peers:** unified stale-config evaluation in `vpn.IsPeerConfigStale` across `/api/v1/peers`, `/api/v1/peers/{id}`, `/api/v1/system/updates`, and `MigrateNodeConfigs`:
  - Migrated v1 peers with empty `params_hash` now validate their stored `.conf` AWG parameters directly against the node before reporting drift.
  - `adopted` peers (without generated `.conf`), `infra` peers, and peers bound to secondary interfaces on multi-interface nodes are no longer falsely flagged against the primary interface hash.

## [1.1.0] - 2026-12-20

### Added

- **Industrial Full Control Plane Backup & Restore:** single portable bundle (`nezia.db` online `VACUUM INTO` snapshot + `master.key` + `pki/*` + SHA-256 `manifest.json`) with optional **Argon2id + AES-256-GCM** passphrase encryption (`.nezia-backup.enc`), fail-closed SHA-256 + SQLite `PRAGMA integrity_check` verification, automatic `pre-restore` rollback snapshot, local backup rotation, CLI (`nezia backup export|verify|restore`), and 1-click WebUI export/verify/restore in *Settings → Maintenance*.
- **Dashboard Host Breakdown & Top-5 Consumers:** interactive multi-node host strip (live CPU, online count, and per-host calendar-month traffic), host-scoped KPIs excluding `infra`/backbone tunnels from client traffic double-counting, and a Top-5 monthly consumers card.
- **Infrastructure Peer Classification (`device_type=infra`) & Native `.conf` Comment Parsing:** separates backbone/router trunks from end-user client devices (dedicated `Infra` filter tab, excluded from per-user client totals, editable in Peer Drawer) and reads native `# comment` peer names on Safe-Merge adoption.

### Fixed

- **Safe-Merge Owner Selection:** `ensureDefaultOwner` now strictly selects an admin account (`is_admin=true`) instead of the most recently created user.
- **Legacy Agent Env Compatibility:** `nezia-agent` now accepts legacy `NEZIA_AGENT_MP_ENDPOINT` and `NEZIA_AGENT_{CA,CLIENT}_*` environment variables alongside `NEZIA_*` for seamless upgrades from `v0.10.x`.

## [1.0.0] - 2026-12-20

### Added

- **Unified Go 1.27 Control Plane (`nezia`) & Pull-Only Edge Agent (`nezia-agent`):** static `CGO_ENABLED=0` binaries under `AGPL-3.0-only` (~19–25 MiB RAM, zero PostgreSQL, Nginx, or Docker Compose required on clean hosts).
- **Privilege Separation:** unprivileged `nezia.service` (`User=nezia`, 0 `CAP_NET_ADMIN`) communicates with `nezia-agent.service` over a local Unix socket or TLS 1.3 mTLS (`/agent/v1`). Server VPN private keys never enter SQLite.
- **Embedded Pure-Go SQLite (WAL):** split read/write connection pools (`MaxOpenConns(1)` writer + `BEGIN IMMEDIATE`), `AES-256-GCM` encryption at rest for TOTP/bot secrets, hot online `VACUUM INTO` backups, and zero-cron calendar-month traffic accounting (`peer_traffic_monthly`).
- **Three-Tier Dataplane, `Nezia Lite` (`Safe-Merge`) & Xray Reality:** automatic selection across `kernel` (native Linux `amneziawg` DKMS), `userspace` (`amneziawg-go` 3.1+), and `docker` (`Nezia Lite --lite` zero-downtime adoption of `amnezia-awg`, `amnezia-awg2`, and `amnezia-xray` with `D-47 docker-safe`, VLESS Reality provisioning, and clean `nezia uninstall --keep-vpn`).
- **Zero-Downtime Legacy AWG `< 3.1` Upgrade Wizard:** flags AWG `1.0` / `1.5` / `2.0` as critical DPI/IP blocking risks and generates a self-contained parallel **AWG 3.1+ Mode A** migration script + peer cloner without disconnecting existing users.
- **Embedded Svelte 5 Progressive PWA (`Obsidian & Gold`):** desktop & mobile-first Web Admin Panel with Dark/Light/Auto themes, RU/EN i18n, live SSE telemetry, 2-step TOFU SSH node enrolment, peer delegation/transfer, curated VPN client catalog (`#1 DefaultVPN` → `#2 AmneziaVPN` → `#3 AmneziaWG` `.conf`-only notice → `#4 Amnis Router`), and 2-part AmneziaVPN Multi-QR.
- **Service Updates & Protocol Evolution:** version tracking for Control Plane & fleet agents, fail-closed SHA-256 `sudo nezia update` with self-check and automatic rollback, and forward-compatible per-node `ExtraParams` + bulk `migrate-configs`.
- **Optional Built-In Telegram Bot:** in-process `github.com/go-telegram/bot` with live Settings toggle, token redaction, `/weblogin` Web OTP, `/apps`, peer delivery notifications, requests, tickets, and fleet alerts.
- **Native `Amnis` Router & Transit Integration:** `device_type=router` peers (`MTU=1340`, `Keepalive=25`), `/sub/<token>?format=json` v2 with `ETag`/`304`, stateless `nftables` L4 Relays, Smart Entry scripts with SHA-256-verified **Amnis ULM 2.0** lists, `failover_endpoints`, and `AMNIS_S2S`.
- **Verifiable Supply Chain & Docs Site:** Keyless Sigstore Cosign `.bundle`, Syft SPDX SBOMs, GitHub SLSA Build Provenance attestations, VitePress EN/RU documentation site (`https://neziaproject.github.io/nezia/`), and AI-agent `llms.txt` + `SKILL.md`.
