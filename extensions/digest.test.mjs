import { test } from 'node:test'
import assert from 'node:assert/strict'
import { digest } from './pool-monitor/digest.mjs'

const history = {
  start: '2023-12-01', today: '2024-01-01',
  platforms: [
    { account_ids: [1234], name: 'private', days: [
      { date: '2023-12-31', requests: 3, tokens: 40 },
      { date: '2024-01-01', requests: 1000, tokens: 12000 }
    ] },
    { account_ids: [4567], days: [
      { date: '2023-12-30', requests: 7, tokens: 50 },
      { date: '2023-12-31', requests: 5, tokens: 30 }
    ] }
  ]
}

test('digest aggregates by date before taking peaks and only includes closed periods', () => {
  const totals = { end: '2023-12-31', peakDate: '2023-12-31', peakRequests: 8 }
  const first = digest(history)
  assert.deepEqual(first, {
    date: '2024-01-01', due: [],
    items: [
      { key: 'daily', start: '2023-12-31', requests: 8, tokens: 70, ...totals },
      { key: 'weekly', start: '2023-12-25', requests: 15, tokens: 120, ...totals },
      { key: 'monthly', start: '2023-12-01', requests: 15, tokens: 120, ...totals }
    ]
  })
})

test('newly closed reports are due once on rollover or after missed syncs', () => {
  const fresh = digest(history, { date: '2023-12-31' })
  assert.deepEqual(fresh.due, ['daily', 'weekly', 'monthly'])
  assert.deepEqual(digest(history, fresh).due, [])
  assert.deepEqual(digest({ ...history, today: '2024-01-06' }, fresh).due, ['daily'])
  assert.deepEqual(digest({ ...history, today: '2024-01-16' }, fresh).due, ['daily', 'weekly'])
})

test('missing scope and partial periods cannot generate alerts', () => {
  const previous = { date: '2023-12-31' }
  for (const input of [null, { error: 'denied' }, { ...history, platforms: [] }]) {
    const empty = digest(input, previous)
    assert.deepEqual(empty.items, [])
    assert.deepEqual(empty.due, [])
    assert.deepEqual(digest({ ...history, today: '2024-01-02' }, empty).due, [])
  }
  const incomplete = digest({ ...history, start: '2023-12-30' }, previous)
  assert.deepEqual(incomplete.due, ['daily'])
  assert.equal(incomplete.items.length, 1)
})

test('daily digest uses the busiest combined hour when hourly history is present', () => {
  const current_hour = Date.parse('2024-01-01') / 1000
  const platforms = history.platforms.map((p, index) => ({
    ...p, hours: [{ at: current_hour - 3600, requests: index ? 5 : 3, tokens: index ? 30 : 40 }]
  }))
  const { items } = digest({ ...history, platforms, current_hour, timezone: 'UTC' })
  assert.equal(items[0].peakDate, '2023-12-31 23:00 +00:00')
  assert.equal(items[1].peakDate, '2023-12-31')
})
