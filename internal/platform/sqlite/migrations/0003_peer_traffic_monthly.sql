-- Monthly per-peer traffic counters (YYYY-MM UTC) for calendar-month accounting.

CREATE TABLE IF NOT EXISTS peer_traffic_monthly (
    peer_id    TEXT NOT NULL REFERENCES peers(id) ON DELETE CASCADE,
    month      TEXT NOT NULL,
    rx_bytes   INTEGER NOT NULL DEFAULT 0,
    tx_bytes   INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (peer_id, month)
);
CREATE INDEX IF NOT EXISTS idx_peer_traffic_monthly_month ON peer_traffic_monthly(month);
