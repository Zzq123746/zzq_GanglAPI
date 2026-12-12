export function siteOrigin(value) {
  let url
  try { url = new URL(value) } catch {}
  if (!url || url.protocol !== 'https:' || url.username || url.password ||
      url.pathname !== '/' || url.search || url.hash || url.host.includes('*')) {
    throw new Error('请输入完整的 HTTPS 站点地址，不含路径或参数')
  }
  return url.origin
}

export function permissionFor(origin) {
  return { origins: ['https://' + new URL(siteOrigin(origin)).hostname + '/*'] }
}

const timers = [
  ['rate_limit_reset_at', '限流'],
  ['overload_until', '过载'],
  ['temp_unschedulable_until', '临时禁调']
]

const signals = new Map([
  ['auth_401', '401 授权异常'],
  ['token_revoked', '授权已撤销'],
  ['workspace_deactivated', '工作区已停用'],
  ['billing_402', '402 计费异常'],
  ['subscription_inactive', '订阅异常']
])

function state(account, now) {
  if (account.status === 'inactive') return ['off', '已停用']
  if (signals.has(account.health_signal)) {
    return ['error', signals.get(account.health_signal), Date.parse(account.temp_unschedulable_until) || undefined]
  }
  if (account.status === 'error') return ['error', '出错']
  if (account.status !== 'active') return ['error', '状态未知']
  if (!account.schedulable) return ['off', '调度关闭']
  if (account.expires_at && Date.parse(account.expires_at) <= now) return ['error', '已到期']
  // Multiple restrictions may overlap; the last one to lift determines recovery.
  let latest = now
  let reason
  for (const [key, label] of timers) {
    const until = Date.parse(account[key])
    if (until > latest) {
      latest = until
      reason = label
    }
  }
  return reason ? ['limited', reason, latest] : ['ok', '正常']
}

function summarize(account, now) {
  if (!Number.isSafeInteger(account?.id) || typeof account.name !== 'string' ||
      typeof account.platform !== 'string' || typeof account.schedulable !== 'boolean' ||
      ['expires_at', ...timers.map(([key]) => key)].some(key =>
        account[key] != null && !Number.isFinite(Date.parse(account[key])))) {
    throw new Error('账号数据格式异常')
  }
  if ('auto_pause_on_expired' in account || 'extra' in account ||
      Object.keys(account.credentials ?? {}).some(key => key !== 'model_mapping')) {
    throw new Error('请仅授权账户查看与用量统计')
  }
  const [kind, label, until] = state(account, now)
  return {
    id: account.id, name: account.name, platform: account.platform, kind, label, until,
    expires: Date.parse(account.expires_at) || undefined,
    stats: account.stats_readable === true
  }
}

export function trackHealth(snapshot, previous) {
  const prior = new Map(previous?.rows.map(row => [row.id, row]))
  for (const row of snapshot.rows) {
    const last = prior.get(row.id)
    if (!last || last.platform !== row.platform) continue
    if (row.kind === 'ok') {
      if (last.kind === 'error' || last.kind === 'limited') row.recovered = snapshot.updated
      else if (last.recovered > snapshot.updated - 3600000) row.recovered = last.recovered
    } else if (row.kind === 'error' && row.label === last.label) {
      row.since = last.since ?? previous.updated
    }
  }
}

export async function readData({ origin, key }, path, request = fetch) {
  const endpoint = siteOrigin(origin) + '/api/v1/admin/accounts'
  if (!/^adm_sc_[a-f0-9]{24}_[a-f0-9]{64}$/.test(key)) throw new Error('请输入受限管理员密钥')
  const response = await request(endpoint + path, {
    credentials: 'omit', redirect: 'error', cache: 'no-store',
    headers: { 'x-api-key': key }, signal: AbortSignal.timeout(20000)
  })
  if (response.status === 401 || response.status === 403) {
    throw new Error('授权失败，请检查密钥、IP 白名单和账户权限')
  }
  if (response.status === 429) throw new Error('请求过于频繁，请稍后重试')
  if (!response.ok) throw new Error('服务异常 HTTP ' + response.status)
  const result = await response.json()
  if (result?.code !== 0 || !result.data) throw new Error('响应格式异常，请检查 GanglAPI 站点')
  return result.data
}

export async function readPool({ origin, key }, request = fetch) {
  const now = Date.now()
  const rows = []
  const ids = new Set()
  let total
  for (let page = 1; ; page++) {
    const data = await readData({ origin, key }, '?page=' + page + '&page_size=100', request)
    if (!Array.isArray(data.items) || data.page !== page ||
        !Number.isSafeInteger(data.total) || data.total < 0) {
      throw new Error('响应格式异常，请检查 GanglAPI 站点')
    }
    total ??= data.total
    for (const account of data.items) {
      const row = summarize(account, now)
      ids.add(row.id)
      rows.push(row)
    }
    if (total !== data.total || ids.size !== rows.length ||
        data.items.length !== Math.min(100, total - (page - 1) * 100)) {
      throw new Error('账号列表发生变化，请重新刷新')
    }
    if (rows.length === total) break
  }
  const order = { error: 0, limited: 1, off: 2, ok: 3 }
  rows.sort((a, b) => order[a.kind] - order[b.kind] || (a.until - b.until || a.id - b.id))
  return { rows, updated: now }
}
