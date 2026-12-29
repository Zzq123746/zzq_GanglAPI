-- Existing clips may have been captured with a paused browser clock.
-- New recordings always use Chromium's native timeline.
ALTER TABLE quality_works ADD COLUMN IF NOT EXISTS native_playback boolean NOT NULL DEFAULT false;
ALTER TABLE quality_works ALTER COLUMN native_playback SET DEFAULT true;
