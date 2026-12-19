---
status: active
version: 1.0
type: reference
context: security-hardening-backlog
tags: [security, hardening, backlog, supply-chain, slsa, mtls, node-agent]
last_audit: 2026-07-22
---

# Security-hardening backlog (phase-mapped)

> Deferred security work, with the reason each was deferred and where it lands.
> Created 2026-07-22 (Phase 1 / CP6.4). The **achievable-on-our-platform**
> hardening is already done — this file tracks the rest so nothing is lost.
> See also [[strategy/nezia-completion-plan]] (phases) and the agent's
> `SECURITY.md` (disclosure policy).

## Current posture (done — the baseline this builds on)

Strong for a small OSS daemon, top-decile on supply chain:

- **Memory-safe** (Go); **pull-only, zero inbound ports**, blast-radius = one
  node (ADR-0005).
- **Supply chain:** cosign-signed checksums + **SBOM (syft/SPDX)** on every
  `nezia-agent` release; static musl build.
- **CI security gates:** `gitleaks` (secrets), `govulncheck` (Go vuln DB),
  `golangci-lint`.
- **Fuzzing:** native Go fuzz targets on the awg/xray reconcile parsers (CP6.4).
- **Runtime:** systemd hardening (NoNewPrivileges, ProtectSystem=full,
  ProtectHome, PrivateTmp) on the agent unit; deb/rpm with an upgrade-safe
  lifecycle.
- **Process:** `SECURITY.md` — private disclosure, coordinated ~90 days, scope.
- **MP exposure:** persistent DOCKER-USER fence restricting the published API to
  the enrolled node (CP6.2a).

## Deferred items

| # | Item | Repo | Why deferred | Target |
| :-- | :-- | :-- | :-- | :-- |
| 1 | De-root / docker-socket-proxy | nezia-agent | Partial gain — the agent's core ops (`exec`/`restart`) are root-equivalent anyway; best done with the container-creation model | **Phase 3** (own-images) |
| 2 | mTLS transport overlay (Nebula) | agent + MP | The proper transport-security fix; replaces the interim X-Node-Token over a fenced link | **Phase 5** (MP-N1) |
| 3 | SLSA provenance (L2+) | nezia-agent CI | Needs a trusted builder; the standard `slsa-github-generator` is GitHub-only. Existing cosign+SBOM is the practical L1 on Gitea | Revisit on platform change / GitHub mirror |
| 4 | OpenSSF Scorecard autogate | nezia-agent CI | The Scorecard action is GitHub-API-centric — will not run on Gitea | Platform-dependent; interim = manual OpenSSF Best-Practices checklist |
| 5 | CI goreleaser bump | nezia-agent CI | Ends the dev-2.15 vs CI-2.7.0 skew; CI-hygiene, not security; costs a cross-image rebuild + push | Next CI-hygiene pass |
| 6 | Dependency automation + OSV alerting | nezia-agent | `govulncheck` covers code-reachable vulns; continuous dep-update + OSV alerting (Renovate-style) is additive | CI-hygiene |

### Detail

1. **De-root / socket-proxy.** The agent runs as root because it drives
   `/run/docker.sock` (root-equivalent). A `docker-socket-proxy` can restrict the
   API verbs to the minimum (`inspect`/`exec`/`restart`), shrinking blast-radius
   if the agent is compromised, but `exec` remains powerful. The clean answer is
   a narrow purpose-built privileged helper (only "sync awg", "sync xray",
   "restart X"), which fits the container-creation model of Phase 3.
2. **mTLS overlay.** Already the ADR-0005 target transport; interim D1 is
   X-Node-Token over the CP6.2a-fenced link. Nebula gives per-node secrets,
   encrypted transport, zero inbound ports. Note: the agent already supports the
   mTLS triple (`NEZIA_AGENT_CA_CERT/CLIENT_CERT/CLIENT_KEY`); enabling it is a
   config change, not new code.
3. **SLSA provenance.** True L2+ provenance requires a trusted builder attesting
   the build. On self-hosted Gitea we could only self-attest (L1), which adds
   ceremony without independent assurance beyond the cosign+SBOM already shipped.
   Prefer to gain it "for free" if/when a GitHub mirror or a trusted-builder path
   exists.
4. **OpenSSF Scorecard.** GitHub-centric tooling. Substitute: fill the OpenSSF
   Best-Practices (CII) Badge questionnaire as a documented checklist to surface
   the same gaps (branch protection, pinned deps, fuzzing — already have this).
5. **CI goreleaser bump.** Bump `ci/Dockerfile.cross` `GORELEASER_VERSION` to
   current, rebuild + push `nezia-agent-ci-cross`. Then the dev binary and CI
   agree on config syntax (the `nfpms.ids` skew that broke a release).
6. **Dependency automation.** A Renovate-equivalent for `go.mod` + OSV feed
   alerting, complementing the reachable-only `govulncheck`.

## Not a gap (recorded to avoid re-litigation)

- Single-maintainer bus factor / CVE latency — inherent to small OSS; mitigated
  by memory-safety, narrow scope, and the disclosure process. Structural, not a
  task.
