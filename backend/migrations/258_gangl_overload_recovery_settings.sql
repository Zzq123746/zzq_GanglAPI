DROP TRIGGER IF EXISTS initialize_overload_probe ON accounts;
DROP TRIGGER IF EXISTS enqueue_overload_first_test ON accounts;
DROP FUNCTION IF EXISTS initialize_overload_probe();
DROP FUNCTION IF EXISTS enqueue_overload_first_test();

-- Retire only automatic admission plans for accounts still waiting for admission.
-- Recovery and administrator-created test plans have their own lifecycle.
DELETE FROM scheduled_test_plans p USING accounts a
WHERE p.account_id = a.id AND p.overload_managed AND a.overload_probe_state = 'new';

WITH released AS (
    UPDATE accounts SET overload_probe_state = '', overload_probe_since = clock_timestamp(),
        updated_at = now() WHERE overload_probe_state = 'new' RETURNING id
)
INSERT INTO scheduler_outbox(event_type, account_id) SELECT 'account_changed', id FROM released;

ALTER TABLE overload_probe_settings ADD COLUMN IF NOT EXISTS recovery_successes integer
    NOT NULL DEFAULT 5 CHECK (recovery_successes BETWEEN 1 AND 100);

CREATE OR REPLACE FUNCTION record_overload_recovery_test() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    paused_account bigint;
    paused_since timestamptz;
    required_passes integer;
BEGIN
    SELECT a.id, a.overload_probe_since INTO paused_account, paused_since
    FROM scheduled_test_plans p JOIN accounts a ON a.id = p.account_id
    WHERE p.id = NEW.plan_id AND a.overload_probe_state = 'paused'
      AND a.deleted_at IS NULL AND a.overload_probe_since <= NEW.started_at
    FOR NO KEY UPDATE OF a;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    SELECT recovery_successes INTO STRICT required_passes FROM overload_probe_settings WHERE singleton;

    INSERT INTO overload_recovery_tests(account_id, plan_id, started_at, finished_at, succeeded)
    VALUES (paused_account, NEW.plan_id, NEW.started_at, NEW.finished_at, NEW.status = 'success')
    ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    -- Different plans for the same account can finish or commit out of order.
    DELETE FROM overload_recovery_tests
    WHERE account_id = paused_account AND (plan_id, started_at) IN (
        SELECT plan_id, started_at FROM overload_recovery_tests WHERE account_id = paused_account
        ORDER BY finished_at DESC, started_at DESC, plan_id DESC OFFSET required_passes
    );

    IF (SELECT count(*) = required_passes AND bool_and(succeeded) FROM overload_recovery_tests
        WHERE account_id = paused_account AND started_at >= paused_since) THEN
        UPDATE accounts SET overload_probe_state = '', overload_probe_since = clock_timestamp(),
            updated_at = now() WHERE id = paused_account;
        INSERT INTO scheduler_outbox(event_type, account_id) VALUES ('account_changed', paused_account);
        DELETE FROM overload_recovery_tests WHERE account_id = paused_account;
    END IF;
    RETURN NEW;
END;
$$;
