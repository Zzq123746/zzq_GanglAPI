-- Opt-in sharing of one probe across subscription groups using the same pool.
-- Existing monitors retain their group-scoped visibility.
ALTER TABLE channel_monitors
    ADD COLUMN IF NOT EXISTS share_with_subscription_groups BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE channel_monitors
    ADD COLUMN IF NOT EXISTS public_on_homepage BOOLEAN NOT NULL DEFAULT FALSE;
