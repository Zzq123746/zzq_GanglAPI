import { assessTokens, capacityMembers } from './quota.mjs'
import { forecast, capacity, capacityReference } from './forecast.mjs'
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
  const reviews = []
  const signals = []
  for (const platform of history?.platforms ?? []) {
    if (platform.anomaly === 'spike' || platform.anomaly === 'drop') {
      const key = JSON.stringify([platform.platform, platform.anomaly])
      signals.push(key)
      const message = platform.anomaly === 'spike' ? '上小时请求量突增' : '上小时请求量骤降'
      if (!previous?.signals?.includes(key) && !messages.includes(message)) messages.push(message)
    }
    const settings = limits[limitKey(origin, platform.platform)]
    if (snapshot.verified === false) continue
    const plan = forecast(platform.forecast, history.current_hour, history.timezone)
    if (!plan.ready || plan.confidence === 'low') continue
    const members = capacityMembers(rows.filter(row => row.stats && row.platform === platform.platform), platform.tokenReport)
    const { limits: reference, sources } = capacityReference(platform.hours, history.current_hour, history.timezone, settings)
    const manual = Object.keys(reference).filter(k => sources[k] === 'manual')
    const custom = manual.length && capacity(plan, members, Object.fromEntries(manual.map(k => [k, reference[k]])))
    const typical = capacity(plan, members, reference, 24, 'p50')
    const balance = platform.tokenReport?.weak ? null : assessTokens(platform.tokenReport, 24, members, reference.tokens)
    if (balance?.status === 'pressure') {
      risks.push(platform.platform)
      if (!previous?.risks?.includes(platform.platform) || previous.reviews?.includes(platform.platform)) {
        messages.push(platform.platform + (balance.complete ? ' 预计整池 Token 持续紧张，请复核容量' :
          ' 计入未测账号的参考用量后仍可能持续紧张，请评估扩容'))
      }
      continue
    }
    if (balance?.status === 'review' && !custom?.first) {
      risks.push(platform.platform)
      reviews.push(platform.platform)
      if (!previous?.risks?.includes(platform.platform)) {
        messages.push(platform.platform + ' 已知余量持续不足，请核实其余 ' + balance.missing + ' 个账号的额度')
      }
      continue
    }
    if (!custom?.first && (!typical.sustained || balance || platform.platform === 'openai')) continue
    risks.push(platform.platform)
    if (!previous?.risks?.includes(platform.platform) || previous.reviews?.includes(platform.platform)) {
      const start = (typical.sustained || custom.first).label.split(' GMT')[0]
      messages.push(platform.platform + ' ' + start + (typical.sustained ?
        ' 起即使解除限流，常规用量仍可能连续两小时超出承载范围' : ' 高需求可能超过手动设置的容量'))
    }
  }
  const summary = digest(history, previous?.summary)
  const labels = { daily: '日报', weekly: '周报', monthly: '月报' }
  if (summary.due.length) messages.push(summary.due.map(k => labels[k]).join('、') + '已生成')
  return { updated, incidents, risks, reviews, signals, summary, messages }
}
