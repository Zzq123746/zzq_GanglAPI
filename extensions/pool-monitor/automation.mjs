import { forecast, capacity } from './forecast.mjs'
import { digest } from './digest.mjs'

export function limitKey(origin, platform) {
  return JSON.stringify([origin, platform, 'hour'])
}

export function monitor({ snapshot, history, origin, limits, previous }) {
  const { rows, updated } = snapshot
  const earlier = new Map(previous?.incidents?.map(item => [item.id, item]))
  const incidents = []
  const messages = []
  let confirmed = 0
  let recovered = 0
  for (const row of rows) {
    const last = earlier.get(row.id)
    if (row.kind === 'ok' && last?.confirmed) recovered++
    if (!['error', 'limited', 'paused'].includes(row.kind)) continue
    const same = last?.label === row.label && updated - previous.updated <= 12 * 60000
    const since = same ? last.since : updated
    const persistent = updated - since >= 5 * 60000
    if (persistent && !last?.confirmed) confirmed++
    incidents.push({ id: row.id, label: row.label, since, confirmed: persistent })
  }
  if (confirmed) messages.push(confirmed + ' 个账号持续异常或受限')
  if (recovered) messages.push(recovered + ' 个账号状态恢复')
  const risks = []
  const signals = []
  for (const platform of history?.platforms ?? []) {
    if (platform.anomaly === 'spike' || platform.anomaly === 'drop') {
      const key = JSON.stringify([platform.platform, platform.anomaly])
      signals.push(key)
      const message = platform.anomaly === 'spike' ? '上小时请求量突增' : '上小时请求量骤降'
      if (!previous?.signals?.includes(key) && !messages.includes(message)) messages.push(message)
    }
    const settings = limits[limitKey(origin, platform.platform)]
    if (snapshot.verified === false || !settings || !Object.keys(settings).length) continue
    const plan = forecast(platform.forecast, history.current_hour, history.timezone)
    if (!plan.ready || plan.confidence === 'low') continue
    const members = rows.filter(row => row.stats && row.platform === platform.platform)
    const result = capacity(plan, members, settings)
    if (result.hoursAtRisk > 0) risks.push(platform.platform)
  }
  if (risks.some(platform => !previous?.risks?.includes(platform))) {
    messages.push('未来 24 小时 P90 用量存在容量风险')
  }
  const summary = digest(history, previous?.summary)
  const labels = { daily: '日报', weekly: '周报', monthly: '月报' }
  if (summary.due.length) messages.push(summary.due.map(k => labels[k]).join('、') + '已生成')
  return { updated, incidents, risks, signals, summary, messages }
}
