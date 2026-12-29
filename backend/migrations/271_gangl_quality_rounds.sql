-- Only a full manual run participates in automatic gallery selection.
-- Existing queued requests have no reliable origin and stay private.
ALTER TABLE quality_queue ADD COLUMN IF NOT EXISTS full_run text NOT NULL DEFAULT '';
-- Keep previously published works and their original expiry intact.
ALTER TABLE quality_works ADD COLUMN IF NOT EXISTS selection text NOT NULL DEFAULT 'manual';
CREATE INDEX IF NOT EXISTS quality_pelican_batch ON quality_results(batch) WHERE kind='pelican';
