import { test } from 'node:test'
import assert from 'node:assert/strict'
import { forecast, capacity } from './pool-monitor/forecast.mjs'
import { readPool, trackHealth } from './pool-monitor/pool.mjs'
import { readHistory } from './pool-monitor/history.mjs'

const config = { origin: 'https://example.com', key: 'adm_sc_' + 'a'.repeat(24) + '_' + 'b'.repeat(64) }
const data = { start: '2026-01-01', today: '2026-01-31', timezone: 'Asia/Shanghai',
  current_hour: 1769817600, platforms: [{ hours: [], platform: 'openai', account_ids: [1], accounts: 1, days: [] }] }
const rows = [{ id: 1, stats: true, platform: 'openai', kind: 'ok' }, { id: 2, kind: 'limited' }]

const now = Date.UTC(2026, 10, 15) / 1000

function hours(n = 24 * 70) {
  return Array.from({ length: n }, (_, i) => {
    const at = now - (n - i) * 3600
    return { at, requests: new Date(at * 1000).getUTCHours() === 8 ? 400 : 100, tokens: 320 }
  })
}

test('hourly models exclude present hour and preserve daily peaks across local timezones', () => {
  const history = hours()
  const plan = forecast(history, now, 'Asia/Shanghai')
  assert.equal(plan.requests.next.length, 24)
  assert.equal(plan.slots[7].slot, '16')
  assert.equal(plan.requests.next[7], 400)
  assert.equal(plan.requests.total, 2700)
  assert.equal(plan.requests.error, 0)
  assert.deepEqual(forecast([...history, { at: now, requests: 99999, tokens: 1 }], now, 'Asia/Shanghai'), plan)
  assert.equal(forecast(hours(600), now, 'UTC').ready, false)
  assert.equal(forecast([], now, 'UTC').ready, false)
})

test('adapts to sustained growth and reports a genuine held-out comparison', () => {
  const history = hours()
  history.forEach((row, i) => { row.requests += Math.floor(i / 24) * 3 })
  const plan = forecast(history, now, 'UTC')
  assert.ok(plan.requests.error < plan.requests.baseline)
  assert.equal(plan.tokens.error, 0)
  history.at(-1).requests = 100000
  const burst = forecast(history, now, 'UTC')
  assert.equal(burst.unusual, true)
  assert.ok(burst.requests.total < 20000)
})

test('capacity changes at expiry and recovery and can distinguish short peaks', () => {
  const plan = forecast(hours(), now, 'UTC')
  const restricted = { ...rows[1], until: (now + 3 * 3600) * 1000 }
  const gap = capacity(plan, [rows[0], restricted], { requests: 80 })
  assert.equal(gap.hoursShort, 1)
  assert.equal(gap.slots[0].available, 1)
  assert.equal(gap.slots[2].available, 2)
  assert.equal(gap.hoursAtRisk, 3)
  assert.equal(capacity(plan, rows, { tokens: 100 }).hoursShort, 24)
  assert.equal(capacity(plan, [{ ...rows[0], expires: now * 1000 }], { requests: 1000 }).slots[0].available, 0)
  assert.equal(capacity(plan, rows, {}).slots, undefined)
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
