-- A bank/app receipt can fund only one personal-collection order per payment method.
CREATE UNIQUE INDEX IF NOT EXISTS payment_orders_manual_receipt_unique
ON payment_orders (payment_type, payment_trade_no)
WHERE provider_key = 'manual' AND payment_trade_no <> '';
