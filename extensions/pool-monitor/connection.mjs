import { siteOrigin } from './pool.mjs'

const encoder = new TextEncoder()

// Keep the non-exportable CryptoKey and sealed connection in one atomic
// record, local to this extension profile. Bind the destination to the key.
async function connectionStore(mode, operation) {
  const db = await new Promise((resolve, reject) => {
    const open = indexedDB.open('pool-monitor', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('settings')
    open.onsuccess = () => resolve(open.result)
    open.onerror = () => reject(open.error)
  })
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction('settings', mode)
      const request = operation(tx.objectStore('settings'))
      tx.oncomplete = () => resolve(request.result)
      tx.onabort = () => reject(tx.error)
    })
  } finally {
    db.close()
  }
}

export async function saveConnection({ origin, key }) {
  const secret = await crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const sealed = await crypto.subtle.encrypt({
    name: 'AES-GCM', iv, additionalData: encoder.encode(origin)
  }, secret, encoder.encode(key))
  await connectionStore('readwrite', store => store.put({ origin, iv, sealed, secret }, 'connection'))
}

export async function loadConnection() {
  const saved = await connectionStore('readonly', store => store.get('connection'))
  if (!saved) return null
  const origin = siteOrigin(saved.origin)
  const value = await crypto.subtle.decrypt({
    name: 'AES-GCM', iv: saved.iv, additionalData: encoder.encode(origin)
  }, saved.secret, saved.sealed)
  return { origin, key: new TextDecoder().decode(value), remember: true }
}

export function forgetConnection() {
  return connectionStore('readwrite', store => store.delete('connection'))
}
