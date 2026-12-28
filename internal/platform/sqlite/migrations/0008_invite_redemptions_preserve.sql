-- Preserve invite_redemptions records when a peer is deleted (ON DELETE SET NULL instead of CASCADE)
-- so deleting a peer never allows re-redeeming a single-use invite (H-17).
PRAGMA foreign_keys = OFF;

CREATE TABLE invite_redemptions_new (
    id          TEXT PRIMARY KEY,
    invite_id   TEXT NOT NULL REFERENCES invites(id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    peer_id     TEXT REFERENCES peers(id) ON DELETE SET NULL,
    redeemed_at TEXT NOT NULL,
    UNIQUE(invite_id, user_id)
);

INSERT INTO invite_redemptions_new (id, invite_id, user_id, peer_id, redeemed_at)
SELECT id, invite_id, user_id, peer_id, redeemed_at FROM invite_redemptions;

DROP TABLE invite_redemptions;
ALTER TABLE invite_redemptions_new RENAME TO invite_redemptions;
CREATE INDEX IF NOT EXISTS idx_invite_redemptions_invite ON invite_redemptions(invite_id, redeemed_at DESC);

PRAGMA foreign_keys = ON;
