-- One aggregate per opted-in monitor. Keep no administrator key material.
CREATE TABLE IF NOT EXISTS gangl_pool_forecasts (
    key_id VARCHAR(24) PRIMARY KEY REFERENCES scoped_admin_api_keys(id) ON DELETE CASCADE,
    history JSONB NOT NULL,
    sampled_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS gangl_pool_forecasts_due_idx
    ON gangl_pool_forecasts (sampled_at, key_id);
