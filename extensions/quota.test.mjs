import test from 'node:test'
import assert from 'node:assert/strict'
import { readQuota, quotaCondition, quotaBlocked, quotaLabel, checkedTokenReport, tokenOutlook } from './pool-monitor/quota.mjs'
import { readPool } from './pool-monitor/pool.mjs'
import { readHistory } from './pool-monitor/history.mjs'
import { monitor } from './pool-monitor/automation.mjs'

const now = Date.UTC(2026, 11, 14, 12)
const at = now / 1000
const stamp = minutes => new Date(now + minutes * 60000).toISOString()
const extra = { codex_usage_updated_at: stamp(-1), codex_5h_used_percent: 40, codex_5h_reset_at: stamp(135),
  codex_7d_used_percent: 73, codex_7d_reset_at: stamp(6000) }
const config = { origin: 'https://example.com', key: 'adm_sc_' + 'a'.repeat(24) + '_' + 'b'.repeat(64) }

test('percentages mean used, and only exhaustion blocks until reset', () => {
  const quota = readQuota(extra, now)
  assert.equal(quotaLabel(quota), '5h 剩 60% · 7d 剩 27%')
  assert.equal(quotaBlocked(quota, now), false)
  const empty = readQuota({ ...extra, codex_7d_used_percent: 100 }, now)
  assert.equal(quotaBlocked(empty, now + 20 * 60000), true)
  assert.equal(quotaBlocked(empty, now + 6000 * 60000), false)
  const stale = readQuota(extra, now + 14 * 60000)
  assert.match(quotaLabel(stale), /过期/)
  const partial = readQuota({ ...extra, codex_5h_reset_at: stamp(-1), codex_7d_used_percent: 91 }, now)
  assert.deepEqual(quotaCondition([quota, empty, stale, partial].map(quota => ({ quota }))),
    { known: 3, full: 2, blocked: 1, low: 1 })
})

test('scoped quota snapshots never authorize other extra fields', async () => {
  const read = extra => readPool(config, async () => Response.json({ code: 0, data: { page: 1, total: 1,
    items: [{ id: 1, platform: 'openai', name: 'a', status: 'active', schedulable: true, extra }] } }))
  assert.ok((await read(extra)).rows[0].quota)
  await assert.rejects(read({ ...extra, email: 'private' }))
  await assert.rejects(read({ other: 'private' }))
})

function sample() {
  const steps = Array.from({ length: 150 }, (_, i) => ({ at: at + i * 600, demand: 90, gap: i < 2 ? 50 : 0, remaining: 110 }))
  return { at, last_ten: 71, last_hour: 500, eligible: 2, waiting: 1, known: 2,
    remaining: 50, waiting_tokens: 1000, next_recovery: at + 1200, next_reset: at + 3600,
    recoveries: [at + 1200], uncertain: 0, typical: steps, high: steps,
    delayed: steps.map((s, i) => ({ ...s, gap: i < 5 ? 50 : 0 })) }
}

test('separates an early gap, the recovery scenario, delays and insufficient coverage', () => {
  const input = sample()
  const result = tokenOutlook(checkedTokenReport(input, 2, at), 1)
  assert.equal(result.gap, 100)
  assert.equal(result.afterGap, 0)
  assert.equal(result.delayedGap, 250)
  assert.equal(result.sustained, false)
  assert.equal(result.demand, 540)
  input.known = 1
  assert.equal(tokenOutlook(checkedTokenReport(input, 2, at), 6).complete, false)
  input.typical[30].at++
  assert.equal(checkedTokenReport(input, 2, at), null)
  assert.equal(checkedTokenReport(sample(), 1, at), null)
})

test('10-minute intervals refresh usage and a quota permission change invalidates the cache', async () => {
  let calls = 0
  const request = async () => {
    calls++
    return Response.json({ code: 0, data: { start: '2026-12-01', today: '2026-12-14', current_hour: at,
      timezone: 'UTC', platforms: [{ platform: 'openai', account_ids: [1, 2], accounts: 2, days: [], hours: [], token_report: sample() }] } })
  }
  const rows = [1, 2].map(id => ({ id, platform: 'openai', stats: true, quota: {} }))
  let h = await readHistory(config, { rows, updated: now }, null, request)
  assert.equal(h.platforms[0].tokenReport.ten, 71)
  h = await readHistory(config, { rows, updated: now + 300000 }, h, request)
  assert.equal(calls, 1)
  h = await readHistory(config, { rows, updated: now + 600000 }, h, request)
  assert.equal(calls, 2)
  rows[0].quota = null
  await readHistory(config, { rows, updated: now + 610000 }, h, request)
  assert.equal(calls, 3)
})

test('alerts require a sustained post-recovery deficit and adequate coverage', () => {
  const input = sample()
  const values = Array(24).fill(540)
  const metric = { p50: values, p80: values, p90: values, p95: values, tested: 240,
    weights: { daily: 1 }, wape: 0.2, baseline_wape: 0.3, coverage90: 0.9 }
  const forecast = { stage: 'weekly', confidence: 'medium', sample_hours: 300, active_hours: 280, requests: metric, tokens: metric }
  const snapshot = { rows: [1, 2].map(id => ({ id, stats: true, kind: 'ok', platform: 'openai' })), updated: now, verified: true }
  const check = previous => monitor({ origin: config.origin, snapshot, previous, limits: {}, history: { start: '2026-12-01',
    today: '2026-12-14', timezone: 'UTC', current_hour: at,
    platforms: [{ platform: 'openai', days: [], hours: [], forecast, tokenReport: checkedTokenReport(input, 2, at) }] } })
  assert.deepEqual(check().risks, [])
  input.typical[2].gap = input.typical[3].gap = 80
  const result = check()
  assert.deepEqual(result.risks, ['openai'])
  assert.equal(check(result).messages.length, 0)
  input.known--
  assert.deepEqual(check().risks, [])
})
