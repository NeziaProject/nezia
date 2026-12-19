---
status: accepted
version: 1.0
type: adr
context: adr
tags: [adr, security, api, auth]
last_audit: 2026-07-08
---

# 0001 — Shared service token for internal API access

**Status:** Accepted (2026-07-08) · Supersedes the "no auth" gap noted in
P1 (archived on `v1-legacy`). Refines foundational decision #8
(API auth was out of scope for the fleet-alignment track; this is the first
increment).

## Context

Every `nezia_api` business router was reachable with no authentication — only a
correlation-id middleware sat in front of the handlers. In production the API port
is **not** published (`docker-compose.prod.yml` has no `ports:`), so it is internal
to the Docker network, not an internet-open door. But the API container mounts
`docker.sock` (full host Docker control), so **any** foothold in the Docker network
would mean unauthenticated control of the VPN infrastructure.

We need a defense-in-depth barrier now, without blocking on a full user-auth design
(JWT + user scopes), and without a fragile multi-step deploy.

## Decision

Introduce a **single shared service token**:

- Config key `API_SERVICE_TOKEN` (in `nezia_core.config.Settings`). The API and the
  bot read the **same** `.env` (`env_file: .env` for both compose services), so one
  value reaches both containers.
- The API verifies it via a FastAPI dependency (`nezia_api.security.require_service_token`)
  applied to all seven business routers; the bot sends it as the `X-Service-Token`
  header from `APIClient`.
- Comparison is constant-time (`secrets.compare_digest`).
- **Enforcement is active only when the token is set.** Unset ⇒ open — this keeps
  local dev and the test suite frictionless and removes the chicken-and-egg from
  rollout (deploy the code first with the token unset = no behavior change; flip the
  token afterwards to enforce).
- Open endpoints: `/` and `/health` (liveness probes). `/health/detailed` is
  protected — it leaks system and business metrics.
- The `Authorization` header is deliberately left free for a future user-scoped JWT
  layer.
- The token lives in SOPS (`secrets/prod.env`) and in the live prod `.env`.

## Consequences

- **+** A network foothold no longer implies API control once the token is set.
- **+** Zero-downtime, order-independent rollout (open-until-set semantics).
- **+** `Authorization` reserved for the eventual per-user JWT/scopes track.
- **−** A single shared secret (no per-caller identity, no scopes, no rotation
  tooling yet) — acceptable for a two-service internal boundary; JWT/user-scopes and
  rotation remain follow-up work.
- **−** "Unset ⇒ open" means a misconfigured prod could silently run unprotected; the
  API logs a loud `WARNING` on startup when the token is absent to catch this.

## Refinement — secure-by-default in production (2026-07-18)

The "unset ⇒ open" default is frictionless for dev/test but unsafe as a **shipping**
default for self-hosters (audit A4). Resolved without losing dev friction:

- `NEZIA_ENV` (default `development`) selects the posture. `is_production` is
  `NEZIA_ENV == "production"`.
- `nezia_api.security.assert_secure_config()` (called from the app lifespan)
  **refuses to start** (`RuntimeError`) when `is_production` and `API_SERVICE_TOKEN`
  is unset — a production API can no longer run unauthenticated. It also warns when
  a production deployment still uses the built-in default `DB_PASSWORD`.
- Dev/test (default env) keep the open-until-set model — only a warning.
- `docker-compose.prod.yml` sets `NEZIA_ENV=production`, so real deployments get
  the guard; the live prod already sets `API_SERVICE_TOKEN`, so no disruption.

Auto-generating a token was rejected: the token is shared (api verifies, bot sends,
both read the same `.env`), so an api-side generated value would not reach the bot.
