import { test } from 'node:test'
import assert from 'node:assert/strict'
import { matchesStatus, readPool, trackHealth, siteOrigin, permissionFor } from './pool-monitor/pool.mjs'

const config = { origin: 'https://example.com', key: 'adm_sc_' + 'a'.repeat(24) + '_' + 'b'.repeat(64) }
const account = { id: 1, name: 'A', platform: 'openai', status: 'active', schedulable: true }
const page = (items, total = items.length, number = 1) =>
  Response.json({ code: 0, data: { items, total, page: number } })

test('only a single HTTPS host can be requested', () => {
  for (const site of ['http://example.com', 'https://*.example.com', 'https://user@example.com',
    'https://example.com/admin', 'https://example.com?token=x', 'https://example.com/#test']) {
    assert.throws(() => siteOrigin(site))
  }
  assert.deepEqual(permissionFor('https://example.com:8443/'), { origins: ['https://example.com/*'] })
})

test('all pages fetched read-only; only summary fields retained', async () => {
  const items = Array.from({ length: 101 }, (_, i) => ({
    ...account, id: i + 1, notes: 'private', credentials: { model_mapping: {} }
  }))
  let n = 0
  const { rows } = await readPool(config, async (url, options) => {
    n++
    assert.equal(url, config.origin + '/api/v1/admin/accounts?page=' + n + '&page_size=100')
    assert.equal(options.redirect, 'error')
    assert.equal(options.credentials, 'omit')
    assert.equal(options.headers['x-api-key'], config.key)
    return page(items.slice((n - 1) * 100, n * 100), items.length, n)
  })
  assert.equal(n, 2)
  assert.equal(rows.length, 101)
  assert.ok(rows.every(row => !('notes' in row || 'credentials' in row)))
})

test('overlapping restrictions use latest reset, elapsed limits clear, inactive stays separate', async () => {
  const past = '2020-01-01T00:00:00Z'
  const future = '2099-01-01T00:00:00Z'
  const items = [
    { rate_limit_reset_at: past }, { status: 'error' }, { status: 'inactive' },
    { schedulable: false }, { expires_at: past }, { rate_limit_reset_at: future },
    { overload_until: future }, { overload_until: future, temp_unschedulable_until: '2100-01-01T00:00:00Z' }
  ].map((fields, i) => ({ ...account, ...fields, id: i + 1 }))
  const { rows } = await readPool(config, async () => page(items))
  assert.deepEqual(rows.map(r => r.label), ['出错', '已到期', '限流', '过载', '临时禁调', '已停用', '调度关闭', '正常'])
  assert.equal(rows[2].until, Date.parse(future))
})

test('partial, duplicate, privileged and invalid responses fail closed', async () => {
  for (const result of [page([account], 101), page([account, account]),
    page([{ ...account, credentials: { api_key: 'private' } }]),
    page([{ ...account, expires_at: 'invalid' }]), Response.json({ code: 1 }),
    new Response('', { status: 403 }), new Response('', { status: 429 })]) {
    await assert.rejects(readPool(config, async () => result))
  }
  assert.deepEqual((await readPool(config, async () => page([]))).rows, [])
})

const available = { total: 1, available: 1, paused_503: 0, rate_limited: 0, errors: 0, unschedulable: 0 }

test('dashboard and account filters agree about 503 pauses and recovery', async () => {
  const paused = { ...available, available: 0, paused_503: 1 }
  const items = Array.from({ length: 17 }, (_, i) => ({
    ...account, id: i + 1, stats_readable: true, availability: i < 15 ? available : paused
  }))
  const snapshot = await readPool(config, async () => page(items))
  assert.equal(snapshot.verified, true)
  const matching = key => snapshot.rows.filter(row => matchesStatus(row, key))
  assert.equal(matching('all').length, 17)
  assert.equal(matching('ok').length, 15)
  assert.deepEqual(matching('paused').map(row => row.id), [16, 17])
  assert.ok(matching('paused').every(row => row.kind === 'paused' && row.label === '503 不可调度'))
  items[16].availability = available
  const after = await readPool(config, async () => page(items))
  trackHealth(after, snapshot)
  assert.equal(after.rows.find(row => row.id === 17).recovered, after.updated)
})

test('dashboard counters may overlap or only include a row in the total', async () => {
  const empty = { ...available, available: 0 }
  const items = [
    { status: 'error', availability: { ...empty, errors: 1, rate_limited: 1 } },
    { schedulable: false, availability: { ...empty, unschedulable: 1 } },
    { availability: empty }, { availability: available, expires_at: '2020-01-01T00:00:00Z' }
  ].map((a, i) => ({ ...account, id: i + 1, ...a }))
  const { rows } = await readPool(config, async () => page(items))
  for (const [key, expected] of Object.entries({ all: [1, 2, 3, 4], ok: [4], off: [2], error: [1], limited: [1], paused: [] })) {
    assert.deepEqual(rows.filter(row => matchesStatus(row, key)).map(row => row.id), expected)
  }
  assert.equal(rows[2].kind, 'off')
  assert.equal(rows[3].expires, undefined)
})

test('legacy responses remain unverified and malformed counts are rejected', async () => {
  assert.equal((await readPool(config, async () => page([account]))).verified, false)
  for (const availability of [null, {}, { ...available, paused_503: 1 }, { ...available, errors: 2 }]) {
    await assert.rejects(readPool(config, async () => page([{ ...account, availability }])))
  }
})
