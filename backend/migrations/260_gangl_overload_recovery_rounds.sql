CREATE TABLE overload_recovery_rounds (
    id bigserial PRIMARY KEY,
    plan_id bigint NOT NULL REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    disabled boolean NOT NULL DEFAULT false,
    UNIQUE (plan_id, started_at)
);

ALTER TABLE scheduled_test_results
    ADD COLUMN recovery_round_id bigint REFERENCES overload_recovery_rounds(id) ON DELETE SET NULL,
    ADD COLUMN recovery_streak integer,
    ADD COLUMN recovery_target integer;
CREATE INDEX scheduled_results_recovery_round ON scheduled_test_results(recovery_round_id, started_at DESC)
    WHERE recovery_round_id IS NOT NULL;

-- Old plans retain only their last protection window.
INSERT INTO overload_recovery_rounds(plan_id, started_at, ended_at, disabled)
SELECT id, protection_started_at, protection_ended_at, protection_disabled
FROM scheduled_test_plans WHERE overload_managed AND protection_started_at IS NOT NULL;

UPDATE scheduled_test_results t SET recovery_round_id = r.id
FROM overload_recovery_rounds r WHERE t.plan_id = r.plan_id AND t.started_at >= r.started_at
AND (r.ended_at IS NULL OR t.finished_at <= r.ended_at);

CREATE FUNCTION save_overload_recovery_round() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO overload_recovery_rounds(plan_id, started_at, ended_at, disabled)
    VALUES (NEW.id, NEW.protection_started_at, NEW.protection_ended_at, NEW.protection_disabled)
    ON CONFLICT (plan_id, started_at) DO UPDATE SET
        ended_at = EXCLUDED.ended_at, disabled = EXCLUDED.disabled;
    RETURN NEW;
END;
$$;
CREATE TRIGGER save_overload_recovery_round
AFTER INSERT OR UPDATE OF protection_started_at, protection_ended_at ON scheduled_test_plans
FOR EACH ROW WHEN (NEW.overload_managed AND NEW.protection_started_at IS NOT NULL)
EXECUTE FUNCTION save_overload_recovery_round();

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

    -- Snapshot the same completion-ordered streak used by the recovery decision.
    WITH ordered AS (
        SELECT succeeded, row_number() OVER (ORDER BY finished_at DESC, started_at DESC, plan_id DESC) AS n
        FROM overload_recovery_tests WHERE account_id = paused_account AND started_at >= paused_since
    )
    UPDATE scheduled_test_results SET recovery_round_id = r.id, recovery_target = required_passes,
        recovery_streak = (SELECT coalesce(min(n) FILTER (WHERE NOT succeeded) - 1, count(*)) FROM ordered)
    FROM overload_recovery_rounds r JOIN scheduled_test_plans p ON p.id = r.plan_id
    WHERE scheduled_test_results.id = NEW.id AND p.account_id = paused_account AND r.started_at = paused_since;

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
