-- Scores are evidence for the gallery only. Leave fingerprints, manual
-- decisions, score history, native quotas and the base switch untouched.
UPDATE quality_states SET data=data||'{"Blocked":false,"Reduced":false,"Wide":false,"Bad":0,"Good":0}'::jsonb
 WHERE kind='pelican' AND (data->>'Blocked'='true' OR data->>'Reduced'='true' OR data->>'Bad'<>'0' OR data->>'Good'<>'0');

-- A planned slot has a stable roster even when fingerprint workers, animation
-- workers or service restarts span several polls. Sheets are cleared on close.
CREATE TABLE IF NOT EXISTS quality_cycles (
 id text PRIMARY KEY,
 slot text NOT NULL UNIQUE,
 revision bigint NOT NULL,
 origin text NOT NULL,
 roster jsonb NOT NULL,
 sheets bytea,
 opened_at timestamptz NOT NULL DEFAULT now(),
 closed_at timestamptz
);
CREATE INDEX IF NOT EXISTS quality_cycles_open ON quality_cycles(opened_at) WHERE closed_at IS NULL;
CREATE INDEX IF NOT EXISTS quality_round_results ON quality_results(batch,account_id,model) WHERE kind='pelican';

-- A publication flag alone must never expose a video or its poster after
-- the author's evidence expires or a later probe withdraws the match.
CREATE OR REPLACE VIEW quality_eligible_works AS
 SELECT w.id,w.model,w.batch,w.published,w.expires_at,w.native_playback,
        (r.data->>'Score')::integer AS score
 FROM quality_works w
 JOIN quality_results r USING(id)
 JOIN quality_states f ON f.account_id=r.account_id AND f.model=r.model AND f.kind='fingerprint'
 JOIN quality_config c ON c.id=1
 WHERE w.expires_at>now() AND octet_length(w.video)>0 AND r.data->>'Verdict'='graded'
   AND f.data->>'Verdict'='match' AND f.data->>'Valid'='3'
   AND (f.data->>'Confidence')::numeric >= coalesce((c.config->>'Confidence')::numeric,90)
   AND coalesce(f.data->>'GradeUntil',f.data->>'Next')::timestamptz>now()
   AND coalesce(nullif(r.data->>'Expected',''),f.data->>'Expected')=f.data->>'Expected'
   AND NOT EXISTS (SELECT 1 FROM quality_states h WHERE h.account_id=r.account_id
     AND h.kind IN ('manual','fingerprint') AND h.data->>'Blocked'='true'
     AND (h.model=r.model OR h.data->>'Wide'='true'));

-- A new probe leader clears any stale progress left by an interrupted process.
CREATE TABLE IF NOT EXISTS quality_probe_progress (
 account_id bigint NOT NULL,
 model text NOT NULL,
 started_at timestamptz NOT NULL,
 PRIMARY KEY(account_id,model)
);
