-- Independent of account availability, quota cooldown and overload recovery.
CREATE TABLE IF NOT EXISTS quality_config (
 id integer PRIMARY KEY CHECK (id=1), revision bigint NOT NULL DEFAULT 1,
 config jsonb NOT NULL DEFAULT '{}', breaker boolean NOT NULL DEFAULT false,
 resumed_at timestamptz NOT NULL DEFAULT now(), activity text NOT NULL DEFAULT '未启用',
 heartbeat timestamptz, budget_date date, requests integer NOT NULL DEFAULT 0
);
INSERT INTO quality_config(id) VALUES (1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS quality_states (
 account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 model text NOT NULL, kind text NOT NULL, data jsonb NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(account_id,model,kind)
);
CREATE TABLE IF NOT EXISTS quality_results (
 id bigserial PRIMARY KEY, batch text NOT NULL, account_id bigint NOT NULL,
 model text NOT NULL, kind text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 data jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS quality_results_time ON quality_results(created_at DESC);
CREATE INDEX IF NOT EXISTS quality_results_target ON quality_results(account_id,model,kind,created_at DESC);
CREATE TABLE IF NOT EXISTS quality_works (
 id bigint PRIMARY KEY REFERENCES quality_results(id) ON DELETE CASCADE,
 batch text NOT NULL, model text NOT NULL, published boolean NOT NULL DEFAULT false,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '48 hours',
 html bytea NOT NULL, poster bytea, video bytea
);
CREATE UNIQUE INDEX IF NOT EXISTS quality_published ON quality_works(batch,model) WHERE published;
CREATE INDEX IF NOT EXISTS quality_expiry ON quality_works(expires_at);
CREATE TABLE IF NOT EXISTS quality_templates (
 id bigserial PRIMARY KEY, grade text NOT NULL, title text NOT NULL, video bytea NOT NULL, sheet bytea NOT NULL
);
CREATE TABLE IF NOT EXISTS quality_queue (
 account_id bigint NOT NULL, model text NOT NULL, kind text NOT NULL, PRIMARY KEY(account_id,model,kind)
);
