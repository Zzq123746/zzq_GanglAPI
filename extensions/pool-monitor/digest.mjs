import { buildReports, hourlyReport } from './reports.mjs'

function aggregate(platforms, field, index) {
  const totals = new Map()
  for (const platform of platforms) {
    for (const row of platform[field]) {
      const key = row[index]
      const sum = totals.get(key) ?? { [index]: key, requests: 0, tokens: 0 }
      sum.requests += row.requests
      sum.tokens += row.tokens
      totals.set(key, sum)
    }
  }
  return [...totals.values()]
}

export function digest(history, previous) {
  const result = { date: history?.today ?? null, items: [], due: [] }
  if (history?.error || !history?.platforms?.length) return result

  const { start, today, platforms, timezone, current_hour } = history
  const reports = buildReports({ start, today, days: aggregate(platforms, 'days', 'date') })
  for (const [key, periods] of Object.entries(reports)) {
    let report = periods.find(period => period.complete)
    if (!report) continue
    if (key === 'daily' && timezone && current_hour && platforms.every(p => Array.isArray(p.hours))) {
      report = hourlyReport(report, aggregate(platforms, 'hours', 'at'), current_hour, timezone)
    }
    const { start, end, requests, tokens, peakDate, peakRequests } = report
    result.items.push({ key, start, end, requests, tokens, peakDate, peakRequests })
    // A closed period first becomes available on the date after its inclusive end.
    if (previous?.date && previous.date <= end && previous.items?.length !== 0) result.due.push(key)
  }
  return result
}
