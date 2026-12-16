-- A NULL pack list keeps the original time-based subscription rules.
ALTER TABLE user_subscriptions ADD COLUMN IF NOT EXISTS quota_packs jsonb;
ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS subscription_quota_usd numeric(20,10);

-- Called inside the usage UPDATE, including batched charges. PostgreSQL
-- re-evaluates the expression on the locked row after concurrent updates.
CREATE OR REPLACE FUNCTION gangl_charge_quota_packs(packs jsonb, charge numeric, at_time timestamptz)
RETURNS jsonb LANGUAGE plpgsql STRICT AS $$
DECLARE
    item record;
    pending numeric := round(charge, 10);
    spent numeric;
    debit numeric;
    boundary timestamptz;
    next_start timestamptz;
BEGIN
    -- A long-running legacy subscription remains a single recurring grant.
    -- Advance it before sorting by expiry, even if several periods elapsed.
    FOR item IN
        SELECT value AS pack, ordinality - 1 AS idx
        FROM jsonb_array_elements(packs) WITH ORDINALITY
        WHERE (value->>'renew_until')::timestamptz > at_time
          AND (value->>'expires_at')::timestamptz <= at_time
    LOOP
        boundary := (item.pack->>'expires_at')::timestamptz;
        next_start := boundary + floor(extract(epoch FROM at_time - boundary) / 2592000) * interval '720 hours';
        packs := jsonb_set(packs, ARRAY[item.idx::text], item.pack || jsonb_build_object(
            'starts_at', next_start,
            'expires_at', least(next_start + interval '720 hours', (item.pack->>'renew_until')::timestamptz),
            'used_usd', 0));
    END LOOP;
    FOR item IN
        SELECT value AS pack, ordinality - 1 AS idx
        FROM jsonb_array_elements(packs) WITH ORDINALITY
        WHERE (value->>'starts_at')::timestamptz <= at_time
          AND (value->>'expires_at')::timestamptz > at_time
          AND NOT coalesce((value->>'refunded')::boolean, false)
        ORDER BY (value->>'expires_at')::timestamptz, ordinality
    LOOP
        EXIT WHEN pending <= 0;
        spent := (item.pack->>'used_usd')::numeric;
        debit := least(pending, (item.pack->>'amount_usd')::numeric - spent);
        IF debit > 0 THEN
            packs := jsonb_set(packs, ARRAY[item.idx::text, 'used_usd'], to_jsonb(spent + debit));
            pending := pending - debit;
        END IF;
    END LOOP;
    -- The usage log and raw counters retain the actual cost of the last
    -- request even if it exceeded the remaining prepaid amount.
    RETURN packs;
END
$$;

-- Reconcile only provable pre-upgrade renewals. Every 30 days of the term
-- must match a completed payment of the same plan, including its exact
-- fulfillment note. Never infer purchases from remaining days alone.
-- Preserve the old promised deadlines while opening prepaid packs now.
WITH paid AS (
    SELECT s.id, s.starts_at, s.expires_at, s.monthly_usage_usd,
           g.monthly_limit_usd AS amount, o.id AS order_id, o.plan_id, o.paid_at,
           row_number() OVER (PARTITION BY s.id ORDER BY o.completed_at, o.id) AS n
    FROM user_subscriptions s
    JOIN groups g ON g.id = s.group_id AND g.monthly_limit_usd > 0 AND g.deleted_at IS NULL
    JOIN payment_orders o ON o.user_id = s.user_id AND o.subscription_group_id = s.group_id
    WHERE s.quota_packs IS NULL AND s.deleted_at IS NULL AND s.status = 'active'
      AND s.expires_at > now() AND s.starts_at + interval '720 hours' > now()
      AND s.expires_at >= s.starts_at + interval '720 hours'
      AND o.subscription_quota_usd IS NULL
      AND o.order_type = 'subscription' AND o.status = 'COMPLETED' AND o.subscription_days = 30
      AND o.completed_at >= s.starts_at AND o.paid_at IS NOT NULL AND o.plan_id IS NOT NULL
      AND ('payment order ' || o.id) = ANY(string_to_array(replace(s.notes, E'\r', ''), E'\n'))
), converted AS (
    SELECT id, jsonb_agg(jsonb_build_object(
        'order_id', order_id, 'starts_at', paid_at,
        'expires_at', starts_at + n * interval '720 hours',
        'amount_usd', amount, 'used_usd', CASE WHEN n = 1 THEN least(amount, monthly_usage_usd) ELSE 0 END
    ) ORDER BY n) AS packs
    FROM paid
    GROUP BY id, starts_at, expires_at
    HAVING count(DISTINCT plan_id) = 1
       AND starts_at + count(*) * interval '720 hours' = expires_at
)
UPDATE user_subscriptions s SET quota_packs = c.packs, updated_at = now()
FROM converted c WHERE s.id = c.id AND s.quota_packs IS NULL;
