-- Monotonic traffic counter baselines for zero-loss delta accumulation (ADR-0005/0011).

ALTER TABLE peers ADD COLUMN last_rx_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE peers ADD COLUMN last_tx_count INTEGER NOT NULL DEFAULT 0;

ALTER TABLE relay_forwards ADD COLUMN last_rx_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE relay_forwards ADD COLUMN last_tx_bytes INTEGER NOT NULL DEFAULT 0;
