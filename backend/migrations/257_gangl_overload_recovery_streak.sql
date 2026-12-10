-- Keep the five most recent completed tests in the current pause. The plan's
-- display-history limit can be smaller than five and can be edited at any time.
CREATE TABLE IF NOT EXISTS overload_recovery_tests (
    account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    plan_id bigint NOT NULL,
    started_at timestamptz NOT NULL,
    finished_at timestamptz NOT NULL,
    succeeded boolean NOT NULL,
    PRIMARY KEY (account_id, plan_id, started_at)
);

-- Record the test, release the account and notify the scheduler in the same
-- transaction as the normal scheduled-test result. A skipped test has no result.
CREATE OR REPLACE FUNCTION record_overload_recovery_test() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    paused_account bigint;
    paused_since timestamptz;
BEGIN
    SELECT a.id, a.overload_probe_since INTO paused_account, paused_since
    FROM scheduled_test_plans p JOIN accounts a ON a.id = p.account_id
    WHERE p.id = NEW.plan_id AND a.overload_probe_state = 'paused'
      AND a.deleted_at IS NULL AND a.overload_probe_since <= NEW.started_at
    FOR NO KEY UPDATE OF a;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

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
        ORDER BY finished_at DESC, started_at DESC, plan_id DESC OFFSET 5
    );

    IF (SELECT count(*) = 5 AND bool_and(succeeded) FROM overload_recovery_tests
        WHERE account_id = paused_account AND started_at >= paused_since) THEN
        UPDATE accounts SET overload_probe_state = '', overload_probe_since = clock_timestamp(),
            updated_at = now() WHERE id = paused_account;
        INSERT INTO scheduler_outbox(event_type, account_id) VALUES ('account_changed', paused_account);
        DELETE FROM overload_recovery_tests WHERE account_id = paused_account;
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER record_overload_recovery_test AFTER INSERT ON scheduled_test_results
FOR EACH ROW EXECUTE FUNCTION record_overload_recovery_test();
