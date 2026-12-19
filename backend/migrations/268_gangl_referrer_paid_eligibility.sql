-- A successfully paid subscription grants referral eligibility immediately.
-- Usage and the seven-day reward window belong to the invited order and do
-- not delay the referrer's ability to invite someone else.
CREATE OR REPLACE FUNCTION gangl_can_invite(account_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM payment_orders
        WHERE user_id = account_id
          AND order_type = 'subscription'
          AND plan_id IS NOT NULL
          AND subscription_days = 30
          AND subscription_quota_usd > 0
          AND pay_amount > 0
          AND amount > 0
          AND status = 'COMPLETED'
          AND paid_at IS NOT NULL
          AND completed_at IS NOT NULL
          AND refund_at IS NULL
          AND refund_amount = 0
    )
$$;
