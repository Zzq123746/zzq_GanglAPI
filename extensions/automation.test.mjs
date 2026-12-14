import { test } from 'node:test'
import assert from 'node:assert/strict'
import { monitor, limitKey } from './pool-monitor/automation.mjs'

function tick(minutes, previous, kind = 'error') {
  const row = { id: 1, name: 'private', kind, label: '401' }
  return monitor({ snapshot: { updated: minutes * 60000, rows: [row] }, previous })
}

test('incident notifications require separated reads, deduplicate and recover', () => {
  const first = tick(0)
  assert.deepEqual(first.messages, [])
  assert.deepEqual(tick(1, first).messages, [])
  const next = tick(5, first)
  assert.equal(next.messages.length, 1)
  assert.ok(!JSON.stringify(next).includes('private'))
  assert.deepEqual(tick(10, next).messages, [])
  assert.deepEqual(tick(15, first).messages, [])
  assert.match(tick(10, next, 'ok').messages[0], /恢复/)
})

test('traffic changes alert once per direction even without capacity settings', () => {
  const platform = { platform: 'a', anomaly: 'spike', days: [] }
  const history = { start: '2026-05-01', today: '2026-06-09', platforms: [platform] }
  const input = { snapshot: { rows: [], updated: 1 }, history, limits: {} }
  const first = monitor(input)
  assert.deepEqual(first.messages, ['上小时请求量突增'])
  assert.deepEqual(monitor({ ...input, previous: first }).messages, [])
  platform.anomaly = 'drop'
  assert.deepEqual(monitor({ ...input, previous: first }).messages, ['上小时请求量骤降'])
  platform.anomaly = ''
  assert.deepEqual(monitor({ ...input, previous: first }).signals, [])
})

test('capacity risks are scoped by site and platform and notified on transition only', () => {
  const current_hour = Date.UTC(2026, 5, 9) / 1000
  const values = Array(24).fill(200)
  const metric = { p50: values, p80: values, p90: values, p95: values, tested: 240,
    weights: { daily: 1 }, wape: 0.2, baseline_wape: 0.3, coverage90: 0.9 }
  const forecast = { stage: 'weekly', confidence: 'medium', sample_hours: 300, active_hours: 280,
    requests: metric, tokens: metric }
  const history = { start: '2026-05-01', today: '2026-06-09', timezone: 'UTC', current_hour,
    platforms: [{ platform: 'a', forecast, days: [] }] }
  const origin = 'https://example.com'
  const snapshot = { updated: current_hour * 1000, rows: [{ id: 1, kind: 'ok', stats: true, platform: 'a' }] }
  const limits = { [limitKey(origin, 'a')]: { requests: 80 } }
  const input = { snapshot, history, limits, origin }
  const first = monitor(input)
  assert.deepEqual(first.risks, ['a'])
  assert.equal(first.messages.length, 1)
  assert.deepEqual(monitor({ ...input, previous: first }).messages, [])
  assert.deepEqual(monitor({ ...input, origin: 'https://other.example.com' }).risks, [])
  forecast.confidence = 'low'
  assert.deepEqual(monitor(input).messages, [])
  assert.deepEqual(monitor(input).risks, [])
})

test('persistent 503 pauses notify once, then notify again on recovery', () => {
  const first = tick(0, undefined, 'paused')
  const repeat = tick(5, first, 'paused')
  assert.equal(repeat.messages.length, 1)
  const still = tick(10, repeat, 'paused')
  assert.equal(still.messages.length, 0)
  assert.match(tick(15, still, 'ok').messages.join(''), /恢复/)
})
