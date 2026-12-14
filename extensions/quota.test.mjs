import test from 'node:test'
import assert from 'node:assert/strict'
import { readQuota, quotaCondition, quotaBlocked, quotaLabel, checkedTokenReport, tokenOutlook, assessTokens, capacityMembers } from './pool-monitor/quota.mjs'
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

const members = n => Array.from({ length: n }, () => ({ kind: 'ok' }))

test('8/15 coverage can be sufficient even when demand exceeds current reserves', () => {
  const input = { ...sample(), known: 8, eligible: 15, remaining: 61852000, last_ten: 3416000,
    last_hour: 8100000, recoveries: [at + 112 * 60], next_recovery: at + 112 * 60 }
  input.typical = input.typical.map(s => ({ ...s, gap: 0, demand: 480000 }))
  const report = checkedTokenReport(input, 15, at)
  const result = assessTokens(report, 24, members(15))
  assert.equal(result.missing, 7)
  assert.equal(result.recovery, at + 112 * 60)
  assert.ok(result.demand > input.remaining)
  assert.equal(result.status, 'covered')
  assert.equal(assessTokens(report, 24, members(15), 1000, 'high').status, 'supported')
  assert.equal(assessTokens({ ...report, known: 0 }, 24, members(15), 1000), null)
  assert.equal(assessTokens(null, 24, members(15)), null)
})

test('unknown balances are not counted as reserves and only missing accounts can offset the gap', () => {
  const input = { ...sample(), eligible: 15, known: 8, waiting: 0, recoveries: [], next_recovery: 0 }
  const report = checkedTokenReport(input, 15, at)
  const rows = members(15)
  assert.equal(assessTokens(report, 1, rows).status, 'review')
  const pressure = assessTokens(report, 1, rows, 30)
  assert.equal(pressure.status, 'pressure')
  assert.equal(pressure.residual, 30)
  assert.equal(pressure.gap, 100)
  assert.equal(assessTokens(report, 1, rows, 48).status, 'supported')
  assert.equal(assessTokens(report, 1, members(14), 48).status, 'review')
  assert.equal(report.remaining, input.remaining)
  assert.equal(report.typical[0].gap, 50)
  assert.equal(assessTokens({ ...report, known: 15 }, 1, rows, 600).status, 'pressure')
})

test('gaps before recovery remain visible and later capacity cannot cancel them', () => {
  const report = checkedTokenReport({ ...sample(), known: 1 }, 2, at)
  const limited = { kind: 'limited', until: (at + 1200) * 1000 }
  const rows = [limited, { kind: 'ok', expires: now + 1200000 }, { kind: 'paused' }]
  const result = assessTokens(report, 1, rows, 6)
  assert.equal(result.status, 'temporary')
  assert.equal(result.residual, 98)
  const later = { ...report, recoveries: [at + 3600] }
  assert.equal(assessTokens(later, 1, rows, 6).status, 'watch')
  assert.equal(assessTokens({ ...report, recoveries: [at + 900] }, 1, rows, 6).status, 'watch')
  const blocked = { kind: 'ok', quota: { '5h': { remaining: 0, reset: now + 1200000 } } }
  const offline = [limited, blocked, { kind: 'paused' }, { kind: 'error' }, { kind: 'off' }]
  assert.equal(assessTokens(report, 1, offline, 600).residual, 100)
  // The expiring account can serve 50 of the first interval's 90 tokens.
  assert.equal(assessTokens(report, 1, [limited, { kind: 'ok', expires: now + 600000 }], 300).residual, 50)
})

test('earlier load sharing may save measured quota but unused throughput is never banked', () => {
  const input = { ...sample(), known: 1, waiting: 0, recoveries: [], next_recovery: 0 }
  const report = checkedTokenReport(input, 2, at)
  report.typical = report.typical.map((s, i) => ({ ...s, gap: i === 2 || i === 3 ? 50 : 0 }))
  const result = assessTokens(report, 1, members(2), 150)
  assert.equal(result.status, 'review')
  assert.equal(result.residual, 0)
  report.typical[0].demand = report.typical[1].demand = 0
  assert.equal(assessTokens(report, 1, members(2), 150).status, 'pressure')
})

test('alerts distinguish incomplete evidence from sustained pressure and notify on escalation', () => {
  const input = sample()
  const values = Array(24).fill(540)
  const metric = { p50: values, p80: values, p90: values, p95: values, tested: 240,
    weights: { daily: 1 }, wape: 0.2, baseline_wape: 0.3, coverage90: 0.9 }
  const forecast = { stage: 'weekly', confidence: 'medium', sample_hours: 300, active_hours: 280, requests: metric, tokens: metric }
  const snapshot = { rows: [1, 2].map(id => ({ id, stats: true, kind: 'ok', platform: 'openai' })), updated: now, verified: true }
  const hours = []
  const check = previous => monitor({ origin: config.origin, snapshot, previous, limits: {}, history: { start: '2026-12-01',
    today: '2026-12-14', timezone: 'UTC', current_hour: at,
    platforms: [{ platform: 'openai', days: [], hours, forecast, tokenReport: checkedTokenReport(input, 2, at) }] } })
  assert.deepEqual(check().risks, [])
  input.typical[2].gap = input.typical[3].gap = 80
  const result = check()
  assert.deepEqual(result.risks, ['openai'])
  assert.equal(check(result).messages.length, 0)
  input.known--
  const review = check()
  assert.deepEqual(review.risks, ['openai'])
  assert.match(review.messages[0], /核实其余 1 个账号/)
  assert.deepEqual(check(review).messages, [])
  for (let i = 1; i <= 72; i++) hours.push({ at: at - i * 3600, requests: 10, tokens: 60, active: 2 })
  const elevated = check(review)
  assert.match(elevated.messages[0], /评估扩容/)
  assert.deepEqual(check(elevated).messages, [])
  for (const hour of hours) hour.tokens = 2400
  input.waiting = input.next_recovery = 0
  input.recoveries = []
  assert.deepEqual(check().risks, [])
  for (const hour of hours) hour.tokens = 60
  forecast.confidence = 'low'
  assert.deepEqual(check().messages, [])
})

test('inventory reconciles every account with current, waiting, offline and shared balances', () => {
  const input = sample()
  const ids = [1, 2, 3, 4]
  input.inventory = [
    { id: 1, state: 'ready', source: 'peer', left: 50, five: 200, week: 1000, calibration: 'ignored' },
    { id: 2, state: 'waiting', source: 'history', left: 1000, five: 1000, week: 3000, ready: at + 1200 },
    { id: 3, state: 'offline', source: 'current', left: 600, five: 800, week: 2000 },
    { id: 4, state: 'offline', source: 'shared', left: 0, five: 0, week: 0 }
  ]
  const check = () => checkedTokenReport(input, 4, at, ids)
  const result = check()
  assert.equal(result.inventory.length, 4)
  assert.equal(result.total, 1650)
  assert.equal(result.remaining, 50)
  assert.equal(result.estimated, 2)
  assert.equal(result.inventory[0].calibration, undefined)
  const rows = ids.map(id => ({ id, kind: 'ok' }))
  const supply = capacityMembers(rows, result)
  assert.deepEqual(supply.map(a => a.id), [1, 2])
  assert.equal(supply[1].until, now + 1200000)
  assert.equal(rows[1].kind, 'ok')
  assert.equal(assessTokens(result, 1, members(4), 99999).status, 'temporary')
  input.inventory[0].source = 'load'
  assert.equal(check().weak, true)
  input.inventory[3].id = 1
  assert.equal(check(), null)
  input.inventory[3].id = 22
  assert.equal(check(), null)
  input.inventory[3].id = 4
  input.remaining++
  assert.equal(check(), null)
  input.remaining--
  input.inventory[1].left++
  assert.equal(check(), null)
})

test('new inventory does not silently drop missing accounts or turn unknown capacity into zero', () => {
  const input = { ...sample(), known: 0, remaining: 0, waiting_tokens: 0, inventory: [
    { id: 1, state: 'ready', source: 'unknown', five: 0, week: 0, left: 0 },
    { id: 2, state: 'waiting', source: 'unknown', five: 0, week: 0, left: 0, ready: at + 1200 }
  ] }
  const result = checkedTokenReport(input, 2, at, [1, 2])
  assert.equal(result.inventory.length, 2)
  assert.equal(tokenOutlook(result, 12), null)
  input.inventory.pop()
  assert.equal(checkedTokenReport(input, 2, at, [1, 2]), null)
})
