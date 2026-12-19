-- Nezia 2.0 initial SQLite schema (ADR-0011).
-- All timestamps are stored as RFC3339Nano UTC strings.

CREATE TABLE IF NOT EXISTS users (
    id             TEXT PRIMARY KEY,
    telegram_id    INTEGER UNIQUE,
    username       TEXT NOT NULL DEFAULT '',
    first_name     TEXT NOT NULL DEFAULT '',
    language       TEXT NOT NULL DEFAULT 'en',
    is_admin       INTEGER NOT NULL DEFAULT 0,
    api_key_hash   TEXT NOT NULL DEFAULT '',
    max_configs    INTEGER,
    rejected_count INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_api_key_hash ON users(api_key_hash) WHERE api_key_hash != '';

CREATE TABLE IF NOT EXISTS admin_accounts (
    id              TEXT PRIMARY KEY,
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    totp_secret_enc TEXT NOT NULL DEFAULT '',
    totp_enabled    INTEGER NOT NULL DEFAULT 0,
    telegram_id     INTEGER UNIQUE,
    last_login_at   TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS web_sessions (
    id         TEXT PRIMARY KEY,
    admin_id   TEXT NOT NULL REFERENCES admin_accounts(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    ip_address TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL,
    last_seen  TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_web_sessions_admin ON web_sessions(admin_id);
CREATE INDEX IF NOT EXISTS idx_web_sessions_expires ON web_sessions(expires_at);

CREATE TABLE IF NOT EXISTS setup_tokens (
    token_hash  TEXT PRIMARY KEY,
    expires_at  TEXT NOT NULL,
    consumed_at TEXT,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS totp_replays (
    scope_hash TEXT NOT NULL,
    code       TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    PRIMARY KEY (scope_hash, code)
);
CREATE INDEX IF NOT EXISTS idx_totp_replays_expires ON totp_replays(expires_at);

CREATE TABLE IF NOT EXISTS bot_otp_challenges (
    id          TEXT PRIMARY KEY,
    code_hash   TEXT NOT NULL UNIQUE,
    admin_id    TEXT NOT NULL REFERENCES admin_accounts(id) ON DELETE CASCADE,
    telegram_id INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    ip_address  TEXT NOT NULL DEFAULT '',
    user_agent  TEXT NOT NULL DEFAULT '',
    expires_at  TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
    id                  TEXT PRIMARY KEY,
    owner_id            TEXT NOT NULL DEFAULT '',
    name                TEXT NOT NULL UNIQUE,
    role                TEXT NOT NULL DEFAULT 'standalone',
    status              TEXT NOT NULL DEFAULT 'active',
    engine              TEXT NOT NULL DEFAULT 'auto',
    safe_merge          INTEGER NOT NULL DEFAULT 0,
    endpoint            TEXT NOT NULL DEFAULT '',
    agent_token_hash    TEXT NOT NULL UNIQUE,
    agent_version       TEXT NOT NULL DEFAULT '',
    poll_interval_sec   INTEGER NOT NULL DEFAULT 30,
    desired_generation  INTEGER NOT NULL DEFAULT 0,
    reported_generation INTEGER NOT NULL DEFAULT 0,
    hardening_profile   TEXT NOT NULL DEFAULT '',
    awg_server_config   TEXT,
    awg_client_params   TEXT,
    xray_server_config  TEXT,
    last_audit          TEXT,
    telemetry           TEXT,
    last_seen_at        TEXT,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS node_interfaces (
    id             TEXT PRIMARY KEY,
    node_id        TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    protocol       TEXT NOT NULL DEFAULT 'awg',
    engine         TEXT NOT NULL DEFAULT 'kernel',
    container_name TEXT NOT NULL DEFAULT '',
    config_path    TEXT NOT NULL DEFAULT '',
    listen_port    INTEGER NOT NULL DEFAULT 0,
    subnet_prefix  TEXT NOT NULL DEFAULT '',
    server_pubkey  TEXT NOT NULL DEFAULT '',
    client_params  TEXT,
    adopted        INTEGER NOT NULL DEFAULT 0,
    is_primary     INTEGER NOT NULL DEFAULT 0,
    rx_bytes       INTEGER NOT NULL DEFAULT 0,
    tx_bytes       INTEGER NOT NULL DEFAULT 0,
    peer_count     INTEGER NOT NULL DEFAULT 0,
    updated_at     TEXT NOT NULL,
    UNIQUE(node_id, name)
);

CREATE TABLE IF NOT EXISTS relay_forwards (
    id             TEXT PRIMARY KEY,
    relay_node_id  TEXT REFERENCES nodes(id) ON DELETE SET NULL,
    target_node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    protocol       TEXT NOT NULL DEFAULT 'udp',
    listen_host    TEXT NOT NULL,
    listen_port    INTEGER NOT NULL,
    target_port    INTEGER NOT NULL,
    region         TEXT NOT NULL DEFAULT '',
    label          TEXT NOT NULL DEFAULT '',
    is_default     INTEGER NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 1,
    rx_bytes       INTEGER NOT NULL DEFAULT 0,
    tx_bytes       INTEGER NOT NULL DEFAULT 0,
    packets        INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_relay_forwards_target ON relay_forwards(target_node_id);

CREATE TABLE IF NOT EXISTS peers (
    id                 TEXT PRIMARY KEY,
    user_id            TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id            TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    interface_name     TEXT NOT NULL DEFAULT 'awg0',
    protocol           TEXT NOT NULL DEFAULT 'awg',
    client_id          TEXT NOT NULL,
    name               TEXT NOT NULL,
    status             TEXT NOT NULL DEFAULT 'active',
    origin             TEXT NOT NULL DEFAULT 'managed',
    device_type        TEXT NOT NULL DEFAULT 'standard',
    public_key         TEXT NOT NULL DEFAULT '',
    preshared_key      TEXT NOT NULL DEFAULT '',
    allowed_ips        TEXT NOT NULL DEFAULT '',
    routed_cidrs       TEXT NOT NULL DEFAULT '',
    vpn_uri            TEXT NOT NULL DEFAULT '',
    raw_conf           TEXT NOT NULL DEFAULT '',
    pending_generation INTEGER NOT NULL DEFAULT 0,
    traffic_rx         INTEGER NOT NULL DEFAULT 0,
    traffic_tx         INTEGER NOT NULL DEFAULT 0,
    last_handshake_at  TEXT,
    expires_at         TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    UNIQUE(node_id, client_id)
);
CREATE INDEX IF NOT EXISTS idx_peers_user ON peers(user_id);
CREATE INDEX IF NOT EXISTS idx_peers_node_iface ON peers(node_id, interface_name);
CREATE UNIQUE INDEX IF NOT EXISTS idx_peers_unique_active_ip
    ON peers(node_id, interface_name, allowed_ips)
    WHERE allowed_ips != '' AND status IN ('active', 'provisioning');

CREATE TABLE IF NOT EXISTS delivery_tokens (
    id               TEXT PRIMARY KEY,
    peer_id          TEXT NOT NULL REFERENCES peers(id) ON DELETE CASCADE,
    token_hash       TEXT NOT NULL UNIQUE,
    created_by       TEXT NOT NULL DEFAULT '',
    expires_at       TEXT,
    revoked_at       TEXT,
    access_count     INTEGER NOT NULL DEFAULT 0,
    last_accessed_at TEXT,
    created_at       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_delivery_tokens_peer ON delivery_tokens(peer_id);

CREATE TABLE IF NOT EXISTS vpn_requests (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id      TEXT NOT NULL DEFAULT '',
    protocol     TEXT NOT NULL DEFAULT 'awg',
    device_type  TEXT NOT NULL DEFAULT 'standard',
    label        TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'pending',
    reason       TEXT NOT NULL DEFAULT '',
    peer_id      TEXT REFERENCES peers(id) ON DELETE SET NULL,
    processed_by TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_vpn_requests_status ON vpn_requests(status);

CREATE TABLE IF NOT EXISTS tickets (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category   TEXT NOT NULL DEFAULT 'general',
    subject    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'open',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tickets_user_status ON tickets(user_id, status);

CREATE TABLE IF NOT EXISTS ticket_messages (
    id         TEXT PRIMARY KEY,
    ticket_id  TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    sender     TEXT NOT NULL,
    body       TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ticket_messages_ticket ON ticket_messages(ticket_id);

CREATE TABLE IF NOT EXISTS traffic_snapshots (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    node_id      TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    total_rx     INTEGER NOT NULL DEFAULT 0,
    total_tx     INTEGER NOT NULL DEFAULT 0,
    active_peers INTEGER NOT NULL DEFAULT 0,
    captured_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_traffic_snapshots_node_time ON traffic_snapshots(node_id, captured_at);

CREATE TABLE IF NOT EXISTS fleet_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    node_id    TEXT NOT NULL DEFAULT '',
    severity   TEXT NOT NULL DEFAULT 'info',
    kind       TEXT NOT NULL,
    message    TEXT NOT NULL,
    details    TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_fleet_events_time ON fleet_events(created_at DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_id   TEXT NOT NULL DEFAULT '',
    contour    TEXT NOT NULL DEFAULT 'web',
    action     TEXT NOT NULL,
    target_id  TEXT NOT NULL DEFAULT '',
    details    TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action_time ON audit_logs(action, created_at DESC);

CREATE TABLE IF NOT EXISTS system_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    encrypted  INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
