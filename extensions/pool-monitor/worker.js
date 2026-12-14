import { permissionFor, readPool, siteOrigin, trackHealth } from './pool.mjs'
import { readHistory } from './history.mjs'
import { monitor, limitKey } from './automation.mjs'
import { loadConnection, saveConnection, forgetConnection } from './connection.mjs'

const session = chrome.storage.session
const alarm = 'pool-refresh'
let pending

async function announce(messages) {
  if (!messages.length || !await chrome.permissions.contains({ permissions: ['notifications'] })) return
  await chrome.notifications.create('pool-update', {
    type: 'basic', iconUrl: chrome.runtime.getURL('icon.png'),
    title: 'GanglAPI 号池监控', message: messages.join('；')
  })
}

async function badge(text, color = '#b63247') {
  await chrome.action.setBadgeBackgroundColor({ color })
  await chrome.action.setBadgeText({ text })
}

async function disconnect() {
  const { config } = await session.get('config')
  await forgetConnection()
  await session.clear()
  await chrome.alarms.clear(alarm)
  await badge('')
  if (chrome.notifications) await chrome.notifications.clear('pool-update').catch(() => {})
  if (config) await chrome.permissions.remove(permissionFor(config.origin))
}

async function sync(input, force, restoreOnly) {
  const { config, snapshot: previous, history: cached, review, error: lastError } = await session.get()
  if (input && config) throw new Error('请先断开当前站点')
  if (restoreOnly && config && previous) {
    if (!await chrome.alarms.get(alarm)) chrome.alarms.create(alarm, { periodInMinutes: 5 })
    return
  }
  let active = config || input
  if (!active) {
    try {
      active = await loadConnection()
    } catch {
      await forgetConnection()
      throw new Error('本机保存的连接无法读取，请重新连接')
    }
    if (!active) {
      await chrome.alarms.clear(alarm)
      return
    }
  }
  const permission = permissionFor(active.origin)
  try {
    if (!await chrome.permissions.contains(permission)) throw new Error('站点未授权，请重新连接')
    const snapshot = await readPool(active)
    trackHealth(snapshot, previous)
    const history = await readHistory(active, snapshot, force ? null : cached)
    const origin = active.origin
    const keys = history?.platforms?.map(p => limitKey(origin, p.platform)) ?? []
    const limits = await chrome.storage.local.get(keys)
    const next = monitor({ snapshot, history, origin, limits, previous: review })
    if (history?.error && !cached?.error) next.messages.push('用量同步失败')
    if (input) {
      if (active.remember) await saveConnection(active)
      else await forgetConnection()
    }
    await session.set({ config: active, snapshot, history, review: next, error: '' })
    if (!config || !await chrome.alarms.get(alarm)) chrome.alarms.create(alarm, { periodInMinutes: 5 })
    const count = snapshot.rows.filter(row => ['error', 'limited', 'paused'].includes(row.kind)).length
    const warning = history?.error || next.risks.length || next.signals.length
    await badge(count > 999 ? '999+' : count ? String(count) : warning ? '!' : '')
    await announce(next.messages).catch(() => {})
  } catch (err) {
    const error = err.constructor === Error ? err.message : '无法同步，请检查站点地址和网络'
    if (!input) {
      await session.set({ config: active, error, history: null, review: null })
      if (!await chrome.alarms.get(alarm)) chrome.alarms.create(alarm, { periodInMinutes: 5 })
      if (!lastError) await announce(['账号同步失败']).catch(() => {})
      await badge('!', '#a5650b')
    } else {
      await forgetConnection()
      await chrome.permissions.remove(permission)
    }
    throw new Error(error)
  }
}

// Coalesce manual and scheduled reads; never let an old result undo a disconnect.
function refresh(input, force = false, restoreOnly = false) {
  if (pending) return pending
  const task = sync(input, force, restoreOnly).finally(() => {
    if (pending === task) pending = null
  })
  pending = task
  return pending
}

chrome.alarms.onAlarm.addListener(({ name }) => {
  if (name === alarm) refresh().catch(() => {})
})
const restore = () => refresh(null, false, true).catch(() => {})
chrome.runtime.onStartup.addListener(restore)
chrome.runtime.onInstalled.addListener(restore)

async function handle(message) {
  if (message.action === 'connect') {
    if (pending) throw new Error('正在同步，请稍后重试')
    await refresh({ origin: siteOrigin(message.origin), key: message.key, remember: message.remember === true })
  } else if (message.action === 'restore') {
    await refresh(null, false, true)
  } else if (message.action === 'refresh') {
    await refresh(null, true)
  } else if (message.action === 'disconnect') {
    const previous = pending
    const task = Promise.resolve(previous).catch(() => {}).then(disconnect).finally(() => {
      if (pending === task) pending = null
    })
    pending = task
    await task
  }
}

chrome.runtime.onMessage.addListener((message, sender, reply) => {
  if (sender.url !== chrome.runtime.getURL('popup.html')) return
  handle(message).then(() => reply({}), err => reply({ error: err.message }))
  return true
})
