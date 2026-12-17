-- 262 used the subscription's original start for the first deadline even
-- when payment came later. 263 only shortened stacked deadlines. Only the
-- first 720-hour boundary can be short: 262 ran during that first period.
WITH short_packs AS (
    SELECT s.id, p.ordinality - 1 AS idx, o.paid_at + interval '720 hours' AS deadline,
           (p.pack->>'used_usd')::numeric < (p.pack->>'amount_usd')::numeric AS has_credit
    FROM user_subscriptions s
    CROSS JOIN LATERAL jsonb_array_elements(s.quota_packs) WITH ORDINALITY AS p(pack, ordinality)
    JOIN payment_orders o ON o.id = (p.pack->>'order_id')::bigint
        AND o.user_id = s.user_id AND o.subscription_group_id = s.group_id
    WHERE s.deleted_at IS NULL
      AND s.expires_at >= s.starts_at + interval '720 hours'
      AND (p.pack->>'expires_at')::timestamptz = s.starts_at + interval '720 hours'
      AND NOT (p.pack ? 'renew_until') AND NOT coalesce((p.pack->>'refunded')::boolean, false)
      AND o.order_type = 'subscription' AND o.subscription_days = 30
      AND o.plan_id IS NOT NULL AND o.subscription_quota_usd IS NULL
      AND o.status = 'COMPLETED' AND o.refund_at IS NULL AND o.refund_amount = 0
      AND o.completed_at >= s.starts_at
      AND ('payment order ' || o.id) = ANY(string_to_array(replace(s.notes, E'\r', ''), E'\n'))
      AND o.paid_at = (p.pack->>'starts_at')::timestamptz
      AND o.paid_at > s.starts_at AND o.paid_at < s.starts_at + interval '720 hours'
    FOR UPDATE OF s
), verified AS (
    -- Several matching grants at the same boundary would be ambiguous.
    SELECT id, min(idx) AS idx, min(deadline) AS deadline, bool_or(has_credit) AS has_credit
    FROM short_packs GROUP BY id HAVING count(*) = 1
)
UPDATE user_subscriptions s
SET quota_packs = jsonb_set(s.quota_packs, ARRAY[v.idx::text, 'expires_at'], to_jsonb(v.deadline)),
    expires_at = greatest(s.expires_at, v.deadline),
    status = CASE WHEN s.status = 'expired' AND s.expires_at <= now()
                       AND v.deadline > now() AND v.has_credit THEN 'active'
                  ELSE s.status END,
    updated_at = now()
FROM verified v WHERE s.id = v.id;
