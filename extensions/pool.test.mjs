import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readPool, siteOrigin, permissionFor } from './pool-monitor/pool.mjs'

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
