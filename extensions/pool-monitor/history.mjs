import { checkedTokenReport } from './quota.mjs'
import { readData } from './pool.mjs'
import { buildReports } from './reports.mjs'
import { checkedForecast } from './forecast.mjs'

function sameScope(rows, platforms) {
  const scope = new Map()
  for (const row of rows) {
    if (!row.stats) continue
    if (!scope.has(row.platform)) scope.set(row.platform, new Set())
    scope.get(row.platform).add(row.id)
  }
  if (!Array.isArray(platforms) || platforms.length !== scope.size) return false
  return platforms.every(({ platform, account_ids: ids, accounts }) => {
    const set = scope.get(platform)
    scope.delete(platform)
    return set && Array.isArray(ids) && ids.length === accounts && ids.length === set.size &&
      ids.every(id => set.delete(id))
  })
}

export async function readHistory(config, snapshot, previous, request = fetch) {
  if (!snapshot.rows.some(row => row.stats)) return null
  const quotaIDs = snapshot.rows.filter(row => row.stats && row.quota).map(row => row.id).sort((a, b) => a - b)
  if (previous && !previous.error && JSON.stringify(previous.quotaIDs) === JSON.stringify(quotaIDs) && snapshot.updated < (previous.current_hour + 3600) * 1000 &&
      snapshot.updated >= previous.updated && Math.floor(snapshot.updated / 600000) === Math.floor(previous.updated / 600000) &&
      sameScope(snapshot.rows, previous.platforms)) return previous
  try {
    const data = await readData(config, '/pool-history', request)
    if (!sameScope(snapshot.rows, data.platforms)) return { error: '统计范围已变化，等待下次同步' }
    const { start, today, timezone, current_hour } = data
    if (typeof timezone !== 'string' || !Number.isSafeInteger(current_hour) ||
        Math.abs(current_hour - Date.parse(today) / 1000) > 38 * 3600) throw new Error()
    new Intl.DateTimeFormat('en', { timeZone: timezone }).format(current_hour * 1000)
    const platforms = data.platforms.map(({ platform, accounts, account_ids, days, hours, forecast, anomaly, health, reports, token_report }) => {
      const { daily } = buildReports({ start, today, days })
      let prev = current_hour - 91 * 86400
      const checked = hours.map(({ at, requests, tokens, active_accounts }) => {
        if (at <= prev || at > current_hour || (current_hour - at) % 3600 ||
            ![at, requests, tokens].every(n => Number.isSafeInteger(n) && n >= 0)) throw new Error()
        prev = at
        const active = Number.isSafeInteger(active_accounts) && active_accounts > 0 &&
          active_accounts <= Math.min(accounts, requests) ? active_accounts : null
        return { at, requests, tokens, active }
      })
      for (const metric of ['requests', 'tokens']) {
        if (checked.reduce((sum, row) => sum + row[metric], 0) !==
            daily.reduce((sum, row) => sum + row[metric], 0)) throw new Error()
      }
      const available = Number.isSafeInteger(health?.available) && health.available >= 0 && health.available <= accounts
        ? health.available : null
      const closed = Array.isArray(reports) ? reports.filter(r => r &&
        ['daily', 'weekly', 'monthly'].includes(r.kind) && r.peak_requests > 0 &&
        Number.isSafeInteger(r.peak_requests) && checked.some(h => h.at === r.peak_at && h.requests === r.peak_requests)
      ).map(({ kind, start, end, peak_requests, peak_at }) => ({ kind, start, end, peak_requests, peak_at })) : []
      return { platform, accounts, account_ids, days: daily.map(period => period.days[0]), available, closed,
        anomaly: ['spike', 'drop'].includes(anomaly) ? anomaly : '',
        hours: checked, forecast: checkedForecast(forecast), tokenReport: checkedTokenReport(token_report, accounts, current_hour, account_ids) }
    })
    return { start, today, timezone, current_hour, platforms, quotaIDs, updated: snapshot.updated }
  } catch {
    return { error: '用量同步失败，请检查统计权限与服务端版本' }
  }
}
