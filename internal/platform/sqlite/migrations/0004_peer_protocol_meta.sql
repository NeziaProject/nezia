-- Track per-peer protocol profile and server params hash for stale-config detection & migration.

ALTER TABLE peers ADD COLUMN protocol_profile TEXT NOT NULL DEFAULT '';
ALTER TABLE peers ADD COLUMN params_hash TEXT NOT NULL DEFAULT '';
