-- Existing subscriptions and orders retain their normal pricing.
ALTER TABLE groups ADD COLUMN IF NOT EXISTS purchase_offer jsonb;
ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS order_offer jsonb;
ALTER TABLE user_subscriptions ADD COLUMN IF NOT EXISTS rate_terms jsonb;
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS rate_charges jsonb;
