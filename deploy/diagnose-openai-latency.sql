-- 最近一小时的 OpenAI 成功请求和上游错误，时间单位为毫秒。
-- 默认 Compose 部署可在仓库根目录执行
-- docker exec -i sub2api-postgres sh -c 'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < deploy/diagnose-openai-latency.sql
-- User-Agent 只能提示来源。旧版探测和普通 Go 客户端都可能归入 go_unknown。
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '15s';

-- 同模型、推理强度和请求类型下对比账号，同时检查有效样本数和输入输出规模。
-- 非流式请求通常没有 TTFT，空值不计入分位数。
SELECT u.group_id, u.model, u.reasoning_effort, u.stream,
       CASE WHEN u.user_agent LIKE 'GanglAPI-Channel-Probe/%' THEN 'probe'
            WHEN u.user_agent LIKE 'GanglAPI-Channel-Speed/%' THEN 'speed'
            WHEN u.user_agent LIKE 'Go-http-client/%' THEN 'go_unknown'
            ELSE 'other' END AS source,
       u.account_id, count(*) AS requests, count(u.first_token_ms) AS ttft_samples,
       round(percentile_cont(0.50) WITHIN GROUP (ORDER BY u.first_token_ms)) AS ttft_p50,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.first_token_ms)) AS ttft_p95,
       round(percentile_cont(0.99) WITHIN GROUP (ORDER BY u.first_token_ms)) AS ttft_p99,
       round(percentile_cont(0.50) WITHIN GROUP (ORDER BY u.duration_ms)) AS duration_p50,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY u.duration_ms)) AS duration_p95,
       round(percentile_cont(0.99) WITHIN GROUP (ORDER BY u.duration_ms)) AS duration_p99,
       round(avg(u.input_tokens)) AS avg_input, round(avg(u.cache_read_tokens)) AS avg_cached,
       round(avg(u.output_tokens)) AS avg_output
FROM usage_logs u
LEFT JOIN groups g ON g.id = u.group_id
LEFT JOIN accounts a ON a.id = u.account_id
WHERE u.created_at >= now() - interval '1 hour' AND u.created_at < now()
  AND coalesce(nullif(g.platform, ''), a.platform) = 'openai'
GROUP BY u.group_id, u.model, u.reasoning_effort, u.stream, source, u.account_id
ORDER BY u.model, u.group_id, u.reasoning_effort, u.stream, source, ttft_p95 DESC NULLS LAST;

-- 统计上游错误日志条数。一条日志可能包含多次尝试，最终 HTTP 状态也可能为 2xx。
SELECT group_id, model, stream,
       CASE WHEN user_agent LIKE 'GanglAPI-Channel-Probe/%' THEN 'probe'
            WHEN user_agent LIKE 'GanglAPI-Channel-Speed/%' THEN 'speed'
            WHEN user_agent LIKE 'Go-http-client/%' THEN 'go_unknown'
            ELSE 'other' END AS source,
       coalesce(upstream_status_code, status_code) AS upstream_status,
       status_code AS final_status, count(*) AS log_rows,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY routing_latency_ms)) AS routing_p95,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY upstream_latency_ms)) AS upstream_p95
FROM ops_error_logs
WHERE created_at >= now() - interval '1 hour' AND created_at < now()
  AND platform = 'openai' AND error_owner = 'provider' AND NOT is_business_limited
GROUP BY group_id, model, stream, source, upstream_status, status_code
ORDER BY log_rows DESC, model, group_id;

ROLLBACK;
