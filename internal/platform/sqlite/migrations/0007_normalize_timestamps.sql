-- Normalize existing variable-width RFC3339Nano timestamps to fixed 9-digit fractional UTC
-- ("YYYY-MM-DDTHH:MM:SS.000000000Z") so SQLite string comparisons are strictly chronological (H-27).

UPDATE web_sessions
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE length(expires_at) != 30;

UPDATE setup_tokens
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE length(expires_at) != 30;

UPDATE totp_replays
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE length(expires_at) != 30;

UPDATE bot_otp_challenges
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE length(expires_at) != 30;

UPDATE peers
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE expires_at IS NOT NULL AND length(expires_at) != 30;

UPDATE traffic_snapshots
SET captured_at = CASE
    WHEN length(captured_at) = 20 AND substr(captured_at, 20, 1) = 'Z' THEN substr(captured_at, 1, 19) || '.000000000Z'
    WHEN instr(captured_at, '.') = 20 AND substr(captured_at, -1) = 'Z' AND length(captured_at) < 30 THEN substr(captured_at, 1, 20) || substr(replace(substr(captured_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE captured_at
END
WHERE length(captured_at) != 30;

UPDATE invites
SET expires_at = CASE
    WHEN length(expires_at) = 20 AND substr(expires_at, 20, 1) = 'Z' THEN substr(expires_at, 1, 19) || '.000000000Z'
    WHEN instr(expires_at, '.') = 20 AND substr(expires_at, -1) = 'Z' AND length(expires_at) < 30 THEN substr(expires_at, 1, 20) || substr(replace(substr(expires_at, 21), 'Z', '') || '000000000', 1, 9) || 'Z'
    ELSE expires_at
END
WHERE expires_at IS NOT NULL AND length(expires_at) != 30;
