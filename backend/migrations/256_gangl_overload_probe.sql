CREATE TABLE overload_probe_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled boolean NOT NULL DEFAULT false,
    recovery_cron text NOT NULL DEFAULT '*/30 * * * *',
    changed_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO overload_probe_settings DEFAULT VALUES;

ALTER TABLE accounts ADD COLUMN overload_probe_state varchar NOT NULL DEFAULT ''
    CHECK (overload_probe_state IN ('', 'new', 'pending', 'protected', 'paused'));
ALTER TABLE accounts ADD COLUMN overload_probe_since timestamptz;
ALTER TABLE scheduled_test_plans ADD COLUMN overload_managed boolean NOT NULL DEFAULT false;
ALTER TABLE scheduled_test_plans ADD COLUMN overload_custom_cron boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX scheduled_test_overload_managed ON scheduled_test_plans(account_id) WHERE overload_managed;
CREATE TABLE overload_probe_visits (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    visited_at timestamptz NOT NULL
);

-- Set the gate in the insert transaction so imports, copies and the creation API
-- cannot expose an untested OAuth account to the scheduler.
CREATE FUNCTION initialize_overload_probe() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.platform = 'openai' AND NEW.type = 'oauth' AND NEW.parent_account_id IS NULL THEN
        IF (SELECT enabled FROM overload_probe_settings WHERE singleton FOR SHARE) THEN
            NEW.overload_probe_state := 'new';
            NEW.overload_probe_since := clock_timestamp();
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER initialize_overload_probe BEFORE INSERT ON accounts
FOR EACH ROW EXECUTE FUNCTION initialize_overload_probe();

CREATE FUNCTION enqueue_overload_first_test() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO scheduled_test_plans(account_id, model_id, cron_expression, next_run_at, overload_managed)
    SELECT NEW.id, COALESCE(
        (SELECT m FROM jsonb_object_keys(CASE WHEN jsonb_typeof(NEW.credentials->'model_mapping') = 'object'
         THEN NEW.credentials->'model_mapping' ELSE '{}'::jsonb END) m
         WHERE m NOT LIKE '%*%' AND m ILIKE 'gpt-%' ORDER BY m LIMIT 1),
        'gpt-5.4'), recovery_cron, now(), true FROM overload_probe_settings;
    RETURN NEW;
END;
$$;
CREATE TRIGGER enqueue_overload_first_test AFTER INSERT ON accounts
FOR EACH ROW WHEN (NEW.overload_probe_state = 'new') EXECUTE FUNCTION enqueue_overload_first_test();
