-- A payment closes enrollment as an invitee. Remember actual quota usage
-- independently of the refund window, including after a plan expires.
ALTER TABLE gangl_referral_members
    ADD COLUMN IF NOT EXISTS has_used_quota boolean NOT NULL DEFAULT false;

-- Keep existing links and their binding dates. Neither a paid order, a
-- seven-day reward nor a quota grant alone is evidence of consumption.
INSERT INTO gangl_referral_members(user_id, has_used_quota)
SELECT user_id, true FROM (
    SELECT user_id FROM user_subscriptions
    WHERE monthly_usage_usd > 0 OR weekly_usage_usd > 0 OR daily_usage_usd > 0
       OR quota_packs @? '$[*] ? (@.used_usd > 0)'
    UNION SELECT invitee_id FROM gangl_referral_orders WHERE first_use_at IS NOT NULL
    UNION SELECT user_id FROM usage_logs WHERE billing_type = 1 AND actual_cost > 0
) AS used
ON CONFLICT (user_id) DO UPDATE SET has_used_quota = true
WHERE NOT gangl_referral_members.has_used_quota;

-- Check on both the dashboard and a new binding. A qualifying paid order
-- need not be linked to a referrer. Re-evaluate its live refund status.
CREATE OR REPLACE FUNCTION gangl_can_invite(account_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM gangl_referral_members WHERE user_id = account_id AND has_used_quota
    ) OR EXISTS (
        SELECT 1 FROM payment_orders
        WHERE user_id = account_id AND order_type = 'subscription' AND plan_id IS NOT NULL
          AND subscription_days = 30 AND subscription_quota_usd > 0 AND pay_amount > 0 AND amount > 0
          AND status = 'COMPLETED' AND completed_at IS NOT NULL
          AND paid_at <= now() - interval '168 hours' AND refund_at IS NULL AND refund_amount = 0
    )
$$;

-- Reuse the positive-debit trigger from 266. Only the first charge of a
-- metering period needs to touch membership. Keep pack settlement separate.
CREATE OR REPLACE FUNCTION gangl_referral_debit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.monthly_usage_usd = 0 THEN
        INSERT INTO gangl_referral_members(user_id, has_used_quota) VALUES (NEW.user_id, true)
        ON CONFLICT (user_id) DO UPDATE SET has_used_quota = true
        WHERE NOT gangl_referral_members.has_used_quota;
    END IF;
    IF NEW.quota_packs IS NOT NULL AND EXISTS (
        SELECT 1 FROM gangl_referral_orders WHERE invitee_id=NEW.user_id AND NOT finished AND first_use_at IS NULL
    ) THEN
        UPDATE gangl_referral_orders ro SET first_use_at=statement_timestamp(),
            due_at=least(ro.due_at,statement_timestamp())
        FROM jsonb_array_elements(NEW.quota_packs) WITH ORDINALITY AS p(pack,n)
        WHERE ro.invitee_id=NEW.user_id AND ro.order_id=(pack->>'order_id')::bigint
          AND NOT ro.finished AND ro.first_use_at IS NULL
          AND (pack->>'used_usd')::numeric>0
          AND (OLD.quota_packs->(n::int-1)->>'used_usd')::numeric=0
          AND NOT coalesce((pack->>'refunded')::boolean,false);
    END IF;
    RETURN NEW;
END
$$;
