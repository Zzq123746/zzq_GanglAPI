import { test } from 'node:test'
import assert from 'node:assert/strict'
import { saveConnection, loadConnection, forgetConnection } from './pool-monitor/connection.mjs'

test('remembered connections survive a new session, bind the site and support forgetting', async t => {
  const rows = new Map()
  const store = {
    put: (value, key) => { rows.set(key, structuredClone(value)); return { result: key } },
    get: key => ({ result: structuredClone(rows.get(key)) }),
    delete: key => { rows.delete(key); return {} }
  }
  globalThis.indexedDB = {
    open() {
      const request = { result: {
        close() {},
        transaction() {
          const tx = { objectStore: () => store }
          queueMicrotask(() => tx.oncomplete())
          return tx
        }
      } }
      queueMicrotask(() => request.onsuccess())
      return request
    }
  }
  t.after(() => { delete globalThis.indexedDB })
  const input = { origin: 'https://example.com', key: 'private-test-value' }
  assert.equal(await loadConnection(), null)
  await saveConnection(input)
  const saved = rows.get('connection')
  assert.equal(saved.secret.extractable, false)
  assert.equal(Object.values(saved).includes(input.key), false)
  assert.deepEqual(await loadConnection(), { ...input, remember: true })
  saved.origin = 'https://other.example.com'
  await assert.rejects(loadConnection)
  await forgetConnection()
  assert.equal(await loadConnection(), null)
})
