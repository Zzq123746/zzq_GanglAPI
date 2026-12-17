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
          AND (value->>'used_usd')::numeric < (value->>'amount_usd')::numeric
        -- Keep charging a started pack even if a different pack expires sooner.
        ORDER BY ((value->>'used_usd')::numeric > 0) DESC,
                 (value->>'expires_at')::timestamptz, ordinality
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

-- Migration 262 used the original term start plus N * 720 hours for
-- pre-upgrade purchases. Correct only that signature on matching paid
-- orders. Never reconstruct missing packs, reset usage or move newer grants.
WITH locked AS (
    SELECT id, user_id, group_id, starts_at, notes, quota_packs
    FROM user_subscriptions
    WHERE quota_packs IS NOT NULL
      AND EXISTS (
          SELECT 1 FROM jsonb_array_elements(quota_packs) p
          WHERE p ? 'order_id' AND NOT (p ? 'renew_until')
            AND (p->>'expires_at')::timestamptz >
                (p->>'starts_at')::timestamptz + interval '720 hours'
      )
    FOR UPDATE
), corrected AS (
    SELECT s.id, p.ordinality, p.pack,
        CASE WHEN o.id IS NOT NULL
            THEN jsonb_set(p.pack, '{expires_at}', to_jsonb(o.paid_at + interval '720 hours'))
            ELSE p.pack
        END AS corrected_pack
    FROM locked s
    CROSS JOIN LATERAL jsonb_array_elements(s.quota_packs) WITH ORDINALITY AS p(pack, ordinality)
    LEFT JOIN payment_orders o ON o.id = (p.pack->>'order_id')::bigint
        AND o.user_id = s.user_id AND o.subscription_group_id = s.group_id
        AND o.order_type = 'subscription' AND o.subscription_days = 30
        AND o.subscription_quota_usd IS NULL AND o.plan_id IS NOT NULL
        AND o.paid_at = (p.pack->>'starts_at')::timestamptz
        AND o.completed_at >= s.starts_at
        AND ('payment order ' || o.id) = ANY(string_to_array(replace(s.notes, E'\r', ''), E'\n'))
        AND NOT (p.pack ? 'renew_until')
        AND (p.pack->>'expires_at')::timestamptz > o.paid_at + interval '720 hours'
        AND (p.pack->>'expires_at')::timestamptz >= s.starts_at + interval '720 hours'
        AND mod(extract(epoch FROM ((p.pack->>'expires_at')::timestamptz - s.starts_at))::numeric, 2592000) = 0
), revised AS (
    SELECT id, jsonb_agg(corrected_pack ORDER BY ordinality) AS packs,
           max(coalesce((corrected_pack->>'renew_until')::timestamptz,
                        (corrected_pack->>'expires_at')::timestamptz)) AS last_expiry
    FROM corrected
    GROUP BY id
    HAVING bool_or(pack IS DISTINCT FROM corrected_pack)
)
UPDATE user_subscriptions s
SET quota_packs = r.packs, expires_at = least(s.expires_at, r.last_expiry), updated_at = now()
FROM revised r WHERE s.id = r.id;
