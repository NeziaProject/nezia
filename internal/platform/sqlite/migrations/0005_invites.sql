-- Shareable onboarding invites (Telegram deep-link & public /invite/<code>)
CREATE TABLE IF NOT EXISTS invites (
    id                   TEXT PRIMARY KEY,
    code                 TEXT NOT NULL UNIQUE,
    label                TEXT NOT NULL DEFAULT '',
    node_id              TEXT NOT NULL DEFAULT '',
    interface_name       TEXT NOT NULL DEFAULT '',
    device_type          TEXT NOT NULL DEFAULT 'standard',
    tunnel_mode          TEXT NOT NULL DEFAULT 'full',
    peer_expiry_days     INTEGER NOT NULL DEFAULT 0,
    max_uses             INTEGER NOT NULL DEFAULT 1,
    used_count           INTEGER NOT NULL DEFAULT 0,
    max_configs_per_user INTEGER,
    expires_at           TEXT,
    revoked_at           TEXT,
    created_by           TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_invites_code ON invites(code);
CREATE INDEX IF NOT EXISTS idx_invites_created ON invites(created_at DESC);

CREATE TABLE IF NOT EXISTS invite_redemptions (
    id          TEXT PRIMARY KEY,
    invite_id   TEXT NOT NULL REFERENCES invites(id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    peer_id     TEXT NOT NULL REFERENCES peers(id) ON DELETE CASCADE,
    redeemed_at TEXT NOT NULL,
    UNIQUE(invite_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_invite_redemptions_invite ON invite_redemptions(invite_id, redeemed_at DESC);
