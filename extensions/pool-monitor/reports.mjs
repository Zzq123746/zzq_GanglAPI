const dayMs = 86400000

function dateMillis(value) {
  const time = Date.parse(value)
  if (typeof value !== 'string' || !Number.isFinite(time) ||
      new Date(time).toISOString().slice(0, 10) !== value) {
    throw new Error('用量日期无效')
  }
  return time
}

function count(value) {
  if (!Number.isSafeInteger(value) || value < 0) throw new Error('用量统计无效')
  return value
}

function append(periods, day, startsPeriod) {
  if (!periods.length || startsPeriod) {
    periods.push({
      start: day.date, complete: startsPeriod, partial: !startsPeriod,
      requests: 0, tokens: 0, peakDate: day.date, peakRequests: 0, days: []
    })
  }
  const period = periods.at(-1)
  period.days.push(day)
  period.end = day.date
  period.requests = count(period.requests + day.requests)
  period.tokens = count(period.tokens + day.tokens)
  if (day.requests > period.peakRequests) {
    period.peakDate = day.date
    period.peakRequests = day.requests
  }
}

export function buildReports({ start, today, days }) {
  const first = dateMillis(start)
  const last = dateMillis(today)
  if (first > last || last - first >= 90 * dayMs || !Array.isArray(days)) {
    throw new Error('用量统计范围无效')
  }
  const usage = new Map()
  for (const { date, requests, tokens } of days) {
    const time = dateMillis(date)
    if (time < first || time > last || usage.has(time)) throw new Error('用量日期重复或超出范围')
    usage.set(time, { date, requests: count(requests), tokens: count(tokens) })
  }

  // Server dates are already local calendar labels. UTC arithmetic avoids browser DST shifts.
  const reports = { daily: [], weekly: [], monthly: [] }
  for (let time = first; time <= last; time += dayMs) {
    const calendar = new Date(time)
    const day = usage.get(time) ?? { date: calendar.toISOString().slice(0, 10), requests: 0, tokens: 0 }
    append(reports.daily, day, true)
    append(reports.weekly, day, calendar.getUTCDay() === 1)
    append(reports.monthly, day, calendar.getUTCDate() === 1)
  }
  for (const periods of Object.values(reports)) {
    periods.reverse()
    periods[0].complete = false
    periods[0].partial = true
  }
  return reports
}

export function hourlyReport(report, hours, currentHour, timezone) {
  if (report.start !== report.end || !Array.isArray(hours)) return report
  const midnight = dateMillis(report.start) / 1000
  const clock = new Intl.DateTimeFormat('en-CA', {
    timeZone: timezone, timeZoneName: 'longOffset', hourCycle: 'h23',
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'
  })
  const usage = new Map()
  count(currentHour)
  for (const { at, requests, tokens } of hours) {
    if (count(at) > currentHour || (currentHour - at) % 3600 || usage.has(at)) {
      throw new Error('小时用量时间无效')
    }
    usage.set(at, { requests: count(requests), tokens: count(tokens) })
  }

  // Walk actual hours around the local day, not a fixed 24 slots: DST can skip or repeat hours.
  const result = []
  const first = midnight - 14 * 3600 + currentHour % 3600
  const last = Math.min(currentHour, midnight + 36 * 3600)
  for (let at = first; at <= last; at += 3600) {
    const parts = Object.fromEntries(clock.formatToParts(at * 1000).map(p => [p.type, p.value]))
    const day = [parts.year, parts.month, parts.day].join('-')
    if (day !== report.start) continue
    const offset = parts.timeZoneName.slice(3) || '+00:00'
    const date = day + ' ' + parts.hour + ':' + parts.minute + ' ' + offset
    append(result, {
      date, partial: at === currentHour, ...(usage.get(at) ?? { requests: 0, tokens: 0 })
    }, result.length === 0)
  }
  const period = result[0]
  // If elapsed-hour bins straddle midnight, the server's calendar totals take precedence.
  if (!period || period.requests !== report.requests || period.tokens !== report.tokens) return report
  return { ...report, hourly: true, days: period.days, peakDate: period.peakDate, peakRequests: period.peakRequests }
}

export function reportCSV(report) {
  const lines = [report.hourly ? '时段,请求数,Token 数' : '日期,请求数,Token 数']
  for (const { date, requests, tokens, partial } of report.days) {
    if (report.hourly) {
      if (typeof date !== 'string' || !/^\d{4}-\d\d-\d\d \d\d:\d\d [+-]\d\d:\d\d$/.test(date)) {
        throw new Error('小时用量日期无效')
      }
      dateMillis(date.slice(0, 10))
    } else {
      dateMillis(date)
    }
    lines.push([partial ? date + '（进行中）' : date, count(requests), count(tokens)].join(','))
  }
  lines.push([report.partial ? '合计（部分周期）' : '合计', count(report.requests), count(report.tokens)].join(','))
  return '\uFEFF' + lines.join('\r\n') + '\r\n'
}
