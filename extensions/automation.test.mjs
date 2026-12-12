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

test('capacity risks are scoped by site and platform and notified on transition only', () => {
  const current_hour = Date.UTC(2026, 5, 9) / 1000
  const hours = Array.from({ length: 1000 }, (_, i) =>
    ({ at: current_hour - (1000 - i) * 3600, requests: 200, tokens: 3000 }))
  const history = { start: '2026-05-01', today: '2026-06-09', timezone: 'UTC', current_hour,
    platforms: [{ platform: 'a', hours, days: [] }] }
  const origin = 'https://example.com'
  const snapshot = { updated: current_hour * 1000, rows: [{ id: 1, kind: 'ok', stats: true, platform: 'a' }] }
  const limits = { [limitKey(origin, 'a')]: { requests: 80 } }
  const input = { snapshot, history, limits, origin }
  const first = monitor(input)
  assert.deepEqual(first.risks, ['a'])
  assert.equal(first.messages.length, 1)
  assert.deepEqual(monitor({ ...input, previous: first }).messages, [])
  assert.deepEqual(monitor({ ...input, origin: 'https://other.example.com' }).risks, [])
})
