-- The settings UI can persist the original defaults even on an unmodified site.
-- Migrate those values once. Preserve custom windows and explicit unlimited retention.
UPDATE settings SET value = '60', updated_at = now()
WHERE key = 'audit_log_retention_days' AND trim(value) = '180';

DO $$
DECLARE
    cfg jsonb;
BEGIN
    SELECT value::jsonb INTO cfg FROM settings WHERE key = 'ops_runtime_log_config' FOR UPDATE;
    IF cfg->'request_retention_days' = '90'::jsonb THEN
        UPDATE settings
        SET value = jsonb_set(cfg, '{request_retention_days}', '60'::jsonb)::text,
            updated_at = now()
        WHERE key = 'ops_runtime_log_config';
    END IF;
EXCEPTION WHEN invalid_text_representation THEN
    -- As in the cleanup worker, never shorten retention on a settings parse failure.
    RAISE WARNING 'Invalid ops_runtime_log_config, skipping request log retention migration';
END $$;
