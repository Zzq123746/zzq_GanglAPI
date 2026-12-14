// Only read passive snapshots attached to the already authorized account page.
const windows = ['5h', '7d']
const fields = new Set(['codex_usage_updated_at',
  ...windows.flatMap(key => ['codex_' + key + '_used_percent', 'codex_' + key + '_reset_at'])])
const stamp = value => typeof value === 'string' && Number.isFinite(Date.parse(value)) ? Date.parse(value) : null

export function readQuota(extra, now) {
  if (extra === undefined) return null
  if (!extra || typeof extra !== 'object' || Array.isArray(extra) ||
      Object.keys(extra).some(k => !fields.has(k))) throw new Error('请仅授权账户查看、用量统计和额度读取')
  const observed = stamp(extra.codex_usage_updated_at)
  const fresh = observed != null && observed <= now && now - observed < 15 * 60000
  const quota = { observed, fresh }
  for (const key of windows) {
    const used = extra['codex_' + key + '_used_percent']
    const rawReset = extra['codex_' + key + '_reset_at']
    const reset = stamp(rawReset)
    if (rawReset != null && reset == null) continue
    if (!Number.isFinite(used) || used < 0 || !fresh || (reset != null && reset <= now)) continue
    quota[key] = { remaining: Math.max(0, 100 - used), reset }
  }
  return quota
}

export function quotaCondition(rows) {
  let full = 0
  let known = 0
  let low = 0
  let blocked = 0
  for (const { quota } of rows) {
    const samples = windows.map(key => quota?.[key]).filter(Boolean)
    if (!samples.length) continue
    known++
    if (samples.length === windows.length) full++
    const left = Math.min(...samples.map(w => w.remaining))
    if (left === 0) blocked++
    else if (left <= 10) low++
  }
  return { full, known, low, blocked }
}

export function quotaBlocked(quota, start) {
  return windows.some(key => {
    const current = quota?.[key]
    return current?.remaining === 0 && (current.reset == null || current.reset > start)
  })
}

export function quotaLabel(quota) {
  if (quota?.observed == null) return '额度未采样'
  if (!quota.fresh) return '额度采样已过期'
  const label = key => {
    const window = quota[key]
    if (!window) return '未知'
    const value = window.remaining
    return (value > 0 && value < 0.1 ? '<0.1' : Number(value.toFixed(1))) + '%'
  }
  return '5h 剩 ' + label('5h') + ' · 7d 剩 ' + label('7d')
}

const count = n => Number.isSafeInteger(n) && n >= 0

export function checkedTokenReport(raw, accounts, hour) {
  if (!raw || ![raw.at, raw.last_ten, raw.last_hour, raw.eligible, raw.known, raw.waiting,
    raw.remaining, raw.waiting_tokens, raw.next_recovery, raw.next_reset, raw.uncertain].every(count) ||
    raw.at < hour || raw.at >= hour + 3600 || raw.last_ten > raw.last_hour || raw.eligible > accounts ||
    raw.known > raw.eligible || raw.waiting > raw.eligible || raw.uncertain > raw.waiting) return null
  const times = raw.recoveries ?? []
  if (!Array.isArray(times) || times.length !== raw.waiting - raw.uncertain ||
      times.some((at, i) => !count(at) || at <= raw.at || at < times[i - 1]) ||
      (times[0] ?? 0) !== raw.next_recovery) return null
  const report = { at: raw.at, ten: raw.last_ten, hour: raw.last_hour, eligible: raw.eligible,
    known: raw.known, waiting: raw.waiting, remaining: raw.remaining, waitingTokens: raw.waiting_tokens,
    recoveries: times, reset: raw.next_reset, uncertain: raw.uncertain }
  for (const key of ['typical', 'high', 'delayed']) {
    const steps = raw[key]
    if (!steps) continue
    if (!Array.isArray(steps) || steps.length > 150) return null
    let expected = raw.at
    report[key] = []
    for (const row of steps) {
      if (!row || row.at !== expected || ![row.demand, row.gap, row.remaining].every(count) || row.gap > row.demand) return null
      const end = Math.min(expected + 600, hour + 3600 * (Math.floor((expected - hour) / 3600) + 1))
      report[key].push({ at: expected, end, demand: row.demand, gap: row.gap, remaining: row.remaining })
      expected = end
    }
    if (expected !== hour + 25 * 3600) return null
  }
  return report
}

// A deficit before recovery is not evidence of a persistent deficit afterwards.
export function tokenOutlook(report, hours, scenario = 'typical') {
  if (!report?.[scenario]?.length || !report.known) return null
  const end = report.at + hours * 3600
  const trim = list => list.filter(s => s.at < end).map(s => {
    if (s.end <= end) return s
    const fraction = (end - s.at) / (s.end - s.at)
    return { ...s, demand: Math.round(s.demand * fraction), gap: Math.round(s.gap * fraction) }
  })
  const steps = trim(report[scenario])
  const complete = report.known === report.eligible
  const first = steps.find(s => s.gap)
  const recovery = report.recoveries[0]
  const last = report.recoveries.at(-1)
  const after = last ? steps.filter(s => s.at >= last) : steps
  const gap = list => list.reduce((sum, s) => sum + s.gap, 0)
  const afterGap = gap(after)
  const delayed = trim(report.delayed ?? [])
  const sustained = after.some((s, i) => s.gap > 0 && after[i + 1]?.gap > 0)
  return { complete, first, gap: gap(steps), recovery, last, afterGap, sustained,
    afterKnown: after.length > 0, delayedGap: gap(delayed), remaining: steps.at(-1)?.remaining,
    demand: steps.reduce((sum, s) => sum + s.demand, 0), steps }
}
