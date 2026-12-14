import { test } from 'node:test'
import assert from 'node:assert/strict'
import { forecast, capacity, capacityReference, chartSeries } from './pool-monitor/forecast.mjs'
import { readPool, trackHealth } from './pool-monitor/pool.mjs'
import { readHistory } from './pool-monitor/history.mjs'

const config = { origin: 'https://example.com', key: 'adm_sc_' + 'a'.repeat(24) + '_' + 'b'.repeat(64) }
const data = { start: '2026-01-01', today: '2026-01-31', timezone: 'Asia/Shanghai',
  current_hour: 1769817600, platforms: [{ hours: [], platform: 'openai', account_ids: [1], accounts: 1, days: [] }] }
const rows = [{ id: 1, stats: true, platform: 'openai', kind: 'ok' }, { id: 2, kind: 'limited' }]

const now = Date.UTC(2026, 10, 15) / 1000

function model() {
  const metric = n => ({
    p50: Array(24).fill(n / 2), p80: Array(24).fill(n), p90: Array(24).fill(n),
    p95: Array(24).fill(n + 10), wape: 0.15, baseline_wape: 0.3, coverage90: 0.89,
    tested: 240, weights: { daily: 0.6, live: 0.4 }
  })
  return { stage: 'ensemble', confidence: 'high', sample_hours: 900, active_hours: 800,
    requests: metric(100), tokens: metric(320) }
}

test('forecast follows server stages and uses the next whole hour in the server zone', () => {
  const server = model()
  const plan = forecast(server, now, 'Asia/Shanghai')
  assert.equal(plan.ready, true)
  assert.equal(plan.slots[0].at, now + 3600)
  assert.equal(plan.slots[7].slot, '16')
  assert.deepEqual(plan.requests, server.requests)
  assert.equal(plan.slots.length, 24)
  for (const stage of ['live', 'daily', 'weekly']) {
    const raw = { ...model(), stage, confidence: 'low' }
    Object.assign(raw.requests, { tested: 0, coverage90: null, wape: null, baseline_wape: null })
    assert.equal(forecast(raw, now, 'UTC').ready, true)
  }
  for (const stage of ['empty', 'idle']) {
    const raw = { stage, confidence: 'low', active_hours: 0, sample_hours: 0 }
    assert.equal(forecast(raw, now, 'UTC').ready, false)
  }
  assert.match(forecast(null, now, 'UTC').status, /需更新/)
})

test('replay compares the last closed day and highlights the largest absolute miss', () => {
  const raw = model()
  raw.requests.recent = { p50: Array(24).fill(50), p90: Array(24).fill(100) }
  const plan = forecast(raw, now, 'UTC')
  const hours = [
    { at: now - 24 * 3600, requests: 20 },
    { at: now - 3600, requests: 220 },
    { at: now, requests: 9000 }
  ]
  const replay = chartSeries(plan, 'requests', 'p95', 1, hours, true)
  assert.equal(replay.actual.length, 24)
  assert.equal(replay.actual[0], 20)
  assert.equal(replay.actual[1], 0)
  assert.equal(replay.actual[23], 220)
  assert.equal(replay.focus, 23)
  assert.equal(replay.values[0], 50)
  const ahead = chartSeries(plan, 'requests', 'p95', 24, hours, false)
  assert.equal(ahead.actual[22], 220)
  assert.equal(ahead.actual[23], null)
  assert.equal(ahead.values[0], 110)
  raw.requests.recent.p90[2] = 20
  const malformed = forecast(raw, now, 'UTC')
  assert.equal(malformed.requests.recent, undefined)
  assert.equal(malformed.ready, true)
})

test('malformed or crossing quantiles cannot drive capacity decisions', () => {
  for (const mutate of [
    raw => { raw.active_hours = 1000 },
    raw => { raw.confidence = 'maybe' },
    raw => { raw.tokens.p80.pop() },
    raw => { raw.requests.p90[2] = 90 },
    raw => { raw.tokens.p95[1] = Number.MAX_SAFE_INTEGER },
    raw => { raw.requests.p50[0] = -1 },
    raw => { raw.requests.wape = '0.3' },
    raw => { raw.tokens.weights.daily = 2 },
    raw => { raw.requests.coverage90 = 1.1 }
  ]) {
    const raw = model()
    mutate(raw)
    assert.equal(forecast(raw, now, 'UTC').ready, false)
  }
})

test('P90 capacity reflects expiry, recovery, and the selected horizon', () => {
  const raw = model()
  raw.requests.p90[7] = raw.requests.p95[7] = 400
  const plan = forecast(raw, now, 'UTC')
  const restricted = { ...rows[1], until: (now + 3 * 3600) * 1000 }
  const gap = capacity(plan, [rows[0], restricted], { requests: 80 })
  assert.equal(gap.hoursShort, 1)
  assert.equal(gap.slots[0].available, 1)
  assert.equal(gap.slots[0].gaps[0].risk, 20)
  assert.equal(gap.slots[2].available, 2)
  assert.equal(gap.hoursAtRisk, 3)
  assert.equal(capacity(plan, [rows[0], restricted], { requests: 80 }, 6).hoursShort, 0)
  assert.equal(capacity(plan, rows, { tokens: 100 }).hoursShort, 24)
  assert.equal(capacity(plan, [{ ...rows[0], expires: now * 1000 }], { requests: 1000 }).slots[0].available, 0)
  assert.equal(capacity(plan, rows, {}).slots[0].required, null)
})

test('old servers and invalid predictions preserve usage reports', async () => {
  for (const forecast of [undefined, { stage: 'weekly' }, model()]) {
    const response = structuredClone(data)
    response.platforms[0].forecast = forecast
    const history = await readHistory(config, { rows, updated: 1 }, null,
      async () => Response.json({ code: 0, data: response }))
    assert.equal(history.platforms[0].days.length, 31)
    assert.deepEqual(history.platforms[0].forecast, !forecast ? null : forecast.requests ? forecast : { invalid: true })
  }
})

test('hourly cache requires exact matching scope and discards incorrect or partial results', async () => {
  let calls = 0
  const request = async url => {
    calls++
    assert.ok(url.endsWith('/accounts/pool-history'))
    return Response.json({ code: 0, data })
  }
  const history = await readHistory(config, { rows, updated: 1 }, null, request)
  assert.equal(history.platforms[0].days.length, 31)
  assert.equal(await readHistory(config, { rows, updated: 2 }, history, request), history)
  assert.equal(await readHistory(config, { rows: [], updated: 3 }, history, request), null)
  assert.ok((await readHistory(config, { rows: [{ ...rows[0], id: 4 }], updated: 4 }, history, request)).error)
  assert.equal(calls, 2)
  const mismatch = structuredClone(data)
  mismatch.platforms[0].hours.push({ at: data.current_hour, requests: 1, tokens: 1 })
  const invalid = await readHistory(config, { rows, updated: 1 }, null, async () =>
    Response.json({ code: 0, data: mismatch }))
  assert.ok(invalid.error)
  assert.equal(invalid.platforms, undefined)
})

test('401 is an authorization signal only and recovery is tracked on the next snapshot', async () => {
  const account = { id: 1, name: 'A', platform: 'openai', status: 'error', schedulable: false, health_signal: 'auth_401' }
  const snapshot = () => readPool(config, async () =>
    Response.json({ code: 0, data: { items: [account], total: 1, page: 1 } }))
  const first = await snapshot()
  assert.equal(first.rows[0].label, '401 授权异常')
  const next = await snapshot()
  trackHealth(next, first)
  assert.equal(next.rows[0].since, first.updated)
  Object.assign(account, { health_signal: null, status: 'active', schedulable: true })
  const recovered = await snapshot()
  trackHealth(recovered, next)
  assert.equal(recovered.rows[0].recovered, recovered.updated)
})

test('503 pauses never return to available capacity just because a timer elapsed', () => {
  const plan = forecast(model(), now, 'UTC')
  const accounts = Array.from({ length: 17 }, (_, i) => ({ kind: i < 15 ? 'ok' : 'paused', until: now * 1000 }))
  const result = capacity(plan, accounts, { requests: 6 })
  assert.ok(result.slots.every(slot => slot.available === 15 && slot.gaps[0].risk === 10))
  assert.equal(result.hoursAtRisk, 24)
  assert.equal(result.hoursShort, 24)
})

test('busy hours use observed activity, reject stale and incomplete samples, allow overrides', () => {
  const hours = Array.from({ length: 48 }, (_, i) => ({
    at: now - (i * 2 + 1) * 3600, active: 2, requests: i < 10 ? 200 : 80, tokens: 800
  }))
  hours[0].requests = 100000
  hours[1].active = 1
  hours.push({ at: now, requests: 1e8, tokens: 1e8, active: 1 })
  hours.push({ at: now - 29 * 86400, requests: 1e8, tokens: 1e8, active: 1 })
  const ref = list => capacityReference(list, now, 'UTC')
  assert.deepEqual(ref(hours).limits, { requests: 100, tokens: 400 })
  assert.deepEqual(ref(hours).samples.requests, { hours: 48, days: 4, busy: 10 })
  assert.deepEqual(ref(hours.slice(0, 23)).limits, {})
  assert.deepEqual(ref(hours.slice(0, 24)).limits, {})
  assert.deepEqual(ref(hours.map(h => ({ ...h, active: null }))).limits, {})
  assert.deepEqual(ref(hours.map(h => ({ ...h, at: h.at - 8 * 86400 }))).limits, {})
  assert.deepEqual(capacityReference(hours, now, 'UTC', { requests: 180 }).limits, { requests: 180, tokens: 400 })
})

test('a temporary limit is distinct from a persistent shortfall, and scenarios follow the chart', () => {
  const plan = forecast(model(), now, 'UTC')
  const limited = { kind: 'limited', until: (now + 5400) * 1000 }
  const accounts = [{ kind: 'ok' }, limited, { kind: 'paused' }, { kind: 'error' }]
  const usual = capacity(plan, accounts, { requests: 40 }, 3, 'p50')
  assert.equal(usual.hoursAtRisk, 1)
  assert.equal(usual.slots[0].required, 2)
  assert.equal(usual.slots[0].potential, 2)
  assert.equal(usual.slots[1].recovered, 1)
  assert.equal(usual.hoursShort, 0)
  const high = capacity(plan, accounts, { requests: 40 }, 3, 'p90')
  assert.equal(high.hoursShort, 3)
  assert.equal(high.sustained, high.slots[0])
  assert.equal(capacity(plan, [], {}, 2).hoursAtRisk, 2)
  assert.equal(capacity(plan, accounts, { tokens: 60 }, 1, 'p50').slots[0].required, 3)
})

test('only valid per-hour active counts enter capacity estimates without hiding reports', async () => {
  for (const active_accounts of [1, 0, null, 2, '1', undefined]) {
    const response = structuredClone(data)
    response.platforms[0].hours.push({ at: data.current_hour, requests: 1, tokens: 20, active_accounts })
    response.platforms[0].days.push({ date: data.today, requests: 1, tokens: 20 })
    const history = await readHistory(config, { rows, updated: 1 }, null,
      async () => Response.json({ code: 0, data: response }))
    assert.equal(history.platforms[0].hours[0].active, active_accounts === 1 ? 1 : null)
  }
})
