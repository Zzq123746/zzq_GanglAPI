-- Speed samples are deliberately separate from availability/check history.
ALTER TABLE channel_monitors ADD COLUMN IF NOT EXISTS speed_test_enabled BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE channel_monitors ADD COLUMN IF NOT EXISTS speed_test_interval_seconds INTEGER NOT NULL DEFAULT 600 CHECK (speed_test_interval_seconds IN (600, 1800, 3600, 10800));

CREATE TABLE IF NOT EXISTS channel_monitor_speed_samples (
    monitor_id BIGINT NOT NULL REFERENCES channel_monitors(id) ON DELETE CASCADE,
    model VARCHAR(200) NOT NULL,
    config_hash VARCHAR(64) NOT NULL,
    last_attempt_at TIMESTAMPTZ NOT NULL,
    samples JSONB NOT NULL DEFAULT '[]'::jsonb,
    PRIMARY KEY (monitor_id, model)
);
