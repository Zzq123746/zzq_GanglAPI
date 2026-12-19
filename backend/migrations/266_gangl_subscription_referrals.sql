-- Subscription credit is never written to the legacy cash rebate ledger.
INSERT INTO settings(key, value) VALUES ('subscription_referrals_enabled','true')
ON CONFLICT (key) DO NOTHING;

-- The first binding, payment or debit wins this unique slot. A row without an
-- inviter permanently closes enrollment, even after refunds / log retention.
CREATE TABLE gangl_referral_members (
    user_id bigint PRIMARY KEY,
    inviter_id bigint,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (user_id <> inviter_id)
);
CREATE INDEX gangl_referral_members_inviter ON gangl_referral_members(inviter_id, created_at DESC);

-- Import only disqualifying history. Do not issue bonuses for old referrals.
INSERT INTO gangl_referral_members(user_id)
SELECT user_id FROM payment_orders WHERE paid_at IS NOT NULL
UNION SELECT user_id FROM user_subscriptions WHERE monthly_usage_usd > 0 OR daily_usage_usd > 0
    OR weekly_usage_usd > 0 OR expires_at <= now() OR status = 'expired'
UNION SELECT user_id FROM user_affiliates WHERE inviter_id IS NOT NULL
UNION SELECT DISTINCT user_id FROM usage_logs WHERE actual_cost > 0;

CREATE TABLE gangl_referral_orders (
    order_id bigint PRIMARY KEY,
    invitee_id bigint NOT NULL,
    inviter_id bigint NOT NULL,
    first_use_at timestamptz,
    due_at timestamptz NOT NULL,
    finished boolean NOT NULL DEFAULT false
);
CREATE INDEX gangl_referral_orders_due ON gangl_referral_orders(due_at, order_id) WHERE NOT finished;
CREATE INDEX gangl_referral_orders_user ON gangl_referral_orders(invitee_id);
CREATE TABLE gangl_referral_rewards (
    invitee_id bigint PRIMARY KEY,
    inviter_id bigint NOT NULL,
    order_id bigint NOT NULL UNIQUE,
    amount_usd numeric(20,10) NOT NULL DEFAULT 10 CHECK (amount_usd > 0),
    earned_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    next_attempt timestamptz,
    claimed_at timestamptz,
    subscription_id bigint,
    pack_order_id bigint,
    pack_expires_at timestamptz,
    CHECK ((claimed_at IS NULL) = (pack_order_id IS NULL))
);
CREATE INDEX gangl_referral_rewards_inviter ON gangl_referral_rewards(inviter_id, earned_at);
CREATE INDEX gangl_referral_rewards_queue ON gangl_referral_rewards(next_attempt) WHERE claimed_at IS NULL;
CREATE INDEX gangl_referral_rewards_pack ON gangl_referral_rewards(pack_order_id) WHERE claimed_at IS NOT NULL;

-- Capture the relation at receipt, before fulfillment. Confirmed manual
-- receipts and provider callbacks share this transition.
CREATE FUNCTION gangl_referral_payment() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    sponsor bigint;
BEGIN
    IF NEW.paid_at IS NOT NULL AND (TG_OP = 'INSERT' OR OLD.paid_at IS NULL) THEN
        INSERT INTO gangl_referral_members(user_id) VALUES(NEW.user_id)
        ON CONFLICT (user_id) DO UPDATE SET user_id = EXCLUDED.user_id
        RETURNING inviter_id INTO sponsor;

        IF sponsor IS NOT NULL AND NEW.order_type = 'subscription' AND NEW.plan_id IS NOT NULL
            AND NEW.subscription_days = 30 AND NEW.subscription_quota_usd > 0 AND NEW.pay_amount > 0 AND NEW.amount > 0
            AND EXISTS (SELECT 1 FROM settings WHERE key='subscription_referrals_enabled' AND value='true')
            AND NOT EXISTS (SELECT 1 FROM gangl_referral_rewards WHERE invitee_id=NEW.user_id)
        THEN
            INSERT INTO gangl_referral_orders(order_id,invitee_id,inviter_id,due_at)
            VALUES(NEW.id,NEW.user_id,sponsor,NEW.paid_at + interval '168 hours')
            ON CONFLICT DO NOTHING;
        END IF;
    END IF;
    IF NEW.order_type = 'subscription' AND NEW.status='COMPLETED'
        AND (TG_OP='INSERT' OR OLD.status IS DISTINCT FROM NEW.status) THEN
        -- Retry unclaimed credits on renewal, including after a restart.
        UPDATE gangl_referral_rewards SET next_attempt=now()
        WHERE inviter_id=NEW.user_id AND claimed_at IS NULL AND expires_at>now();
        IF TG_OP='UPDATE' AND OLD.status LIKE 'REFUND%' THEN
            UPDATE gangl_referral_orders SET due_at=greatest(due_at,clock_timestamp())
            WHERE order_id=NEW.id AND NOT finished;
        END IF;
    END IF;
    IF NEW.status IN ('REFUNDED','PARTIALLY_REFUNDED') THEN
        UPDATE gangl_referral_orders SET finished=true WHERE order_id=NEW.id AND NOT finished;
    END IF;
    IF NEW.status='REFUNDED' AND NEW.order_type='subscription' THEN
        -- A recipient may refund an unused subscription. Return its unspent
        -- bonus to the original claim window, never restart the 30-day clock.
        UPDATE gangl_referral_rewards SET claimed_at=NULL, subscription_id=NULL,
            pack_order_id=NULL, pack_expires_at=NULL, next_attempt=now()
        WHERE pack_order_id=NEW.id AND inviter_id=NEW.user_id;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER gangl_referral_payment AFTER INSERT OR UPDATE OF paid_at,status ON payment_orders
FOR EACH ROW EXECUTE FUNCTION gangl_referral_payment();

-- All metering paths, including batch billing, debit the same subscription
-- row. Capture actual pack transitions in that transaction; never infer a
-- payment from a request, shared group counters or a best-effort usage log.
CREATE FUNCTION gangl_referral_debit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.monthly_usage_usd=0 THEN
        INSERT INTO gangl_referral_members(user_id) VALUES(NEW.user_id) ON CONFLICT DO NOTHING;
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
CREATE TRIGGER gangl_referral_debit AFTER UPDATE OF monthly_usage_usd ON user_subscriptions
FOR EACH ROW WHEN (NEW.monthly_usage_usd > OLD.monthly_usage_usd)
EXECUTE FUNCTION gangl_referral_debit();
