-- Existing protected accounts are due immediately. Older versions did not
-- record a trigger model, so the runner selects a supported text probe.
ALTER TABLE accounts
    ADD COLUMN overload_probe_model text,
    ADD COLUMN overload_recheck_at timestamptz;

CREATE INDEX accounts_protected_recheck_due
    ON accounts (overload_recheck_at NULLS FIRST, id)
    WHERE overload_probe_state = 'protected' AND deleted_at IS NULL;
