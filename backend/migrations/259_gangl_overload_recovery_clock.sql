ALTER TABLE scheduled_test_plans
    ADD COLUMN IF NOT EXISTS protection_started_at timestamptz,
    ADD COLUMN IF NOT EXISTS protection_ended_at timestamptz,
    ADD COLUMN IF NOT EXISTS protection_disabled boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS lease_until timestamptz;

-- Interval expressions repeat from the instant this account entered protection.
-- Explicit calendar schedules (e.g. weekdays at 09:00) keep their calendar meaning.
CREATE OR REPLACE FUNCTION overload_next_recovery(
    expr text, started timestamptz, ended timestamptz, as_of timestamptz, calendar_next timestamptz
) RETURNS timestamptz LANGUAGE plpgsql STABLE AS $$
DECLARE
    fields text[] := regexp_split_to_array(trim(expr), '[[:space:]]+');
    minutes numeric;
    step interval;
BEGIN
    IF started IS NULL OR ended IS NOT NULL THEN
        RETURN NULL;
    END IF;
    IF fields = ARRAY['*','*','*','*','*'] THEN
        minutes := 1;
    ELSIF fields[2:5] = ARRAY['*','*','*','*'] AND fields[1] ~ '^\*/[0-9]+$' THEN
        minutes := substring(fields[1] FROM 3)::numeric;
    ELSIF fields[1] = '0' AND fields[3:5] = ARRAY['*','*','*'] THEN
        IF fields[2] = '*' THEN
            minutes := 60;
        ELSIF fields[2] ~ '^\*/[0-9]+$' THEN
            minutes := 60 * substring(fields[2] FROM 3)::numeric;
        END IF;
    END IF;
    IF minutes IS NULL OR minutes NOT BETWEEN 1 AND 52596000 THEN
        RETURN calendar_next;
    END IF;
    step := minutes::double precision * interval '1 minute';
    RETURN date_bin(step, greatest(as_of, started), started) + step;
END;
$$;

UPDATE scheduled_test_plans p
SET protection_started_at = a.overload_probe_since,
    next_run_at = overload_next_recovery(p.cron_expression, a.overload_probe_since, NULL, now(), p.next_run_at)
FROM accounts a WHERE p.account_id = a.id AND p.overload_managed
    AND p.protection_started_at IS NULL AND a.overload_probe_state = 'paused';

UPDATE scheduled_test_plans SET next_run_at = NULL
WHERE overload_managed AND protection_started_at IS NULL;

-- Both timed recovery and switching off protection leave the paused state.
-- Record the actual transition in the same transaction as the account change.
CREATE OR REPLACE FUNCTION close_overload_recovery_clock() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE scheduled_test_plans SET protection_ended_at = NEW.overload_probe_since,
        protection_disabled = (SELECT NOT enabled FROM overload_probe_settings WHERE singleton),
        next_run_at = NULL
    WHERE account_id = NEW.id AND overload_managed AND protection_started_at = OLD.overload_probe_since;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS close_overload_recovery_clock ON accounts;
CREATE TRIGGER close_overload_recovery_clock AFTER UPDATE OF overload_probe_state ON accounts
FOR EACH ROW WHEN (OLD.overload_probe_state = 'paused' AND NEW.overload_probe_state <> 'paused')
EXECUTE FUNCTION close_overload_recovery_clock();
