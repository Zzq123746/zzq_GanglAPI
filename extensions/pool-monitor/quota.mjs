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

export function checkedTokenReport(raw, accounts, hour, ids) {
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
  if (raw.inventory != null) {
    if (!Array.isArray(raw.inventory) || raw.inventory.length !== accounts || ids?.length !== accounts) return null
    const scope = new Set(ids)
    report.inventory = []
    let known = 0
    let eligible = 0
    let waiting = 0
    let available = 0
    let held = 0
    let total = 0
    for (const item of raw.inventory) {
      if (!item || !scope.delete(item.id)) return null
      const { id, state, source, left, five, week, ready = 0 } = item
      if (![id, left, five, week, ready].every(count) || left > Math.min(five, week) ||
          !['current', 'history', 'peer', 'load', 'unknown', 'shared'].includes(source) ||
          !['ready', 'waiting', 'offline'].includes(state) ||
          (state === 'waiting' ? ready <= report.at : ready !== 0) ||
          (source === 'shared' && (state !== 'offline' || five || week)) ||
          (source === 'unknown' && left)) return null
      if (state !== 'offline') {
        eligible++
        if (source !== 'unknown') known++
      }
      if (state === 'waiting') {
        waiting++
        held += left
      }
      if (state === 'ready') available += left
      total += left
      report.inventory.push({ id, state, source, left, five, week, ready })
    }
    if (!count(total) || known !== report.known || eligible !== report.eligible || waiting !== report.waiting ||
        available !== report.remaining || held !== report.waitingTokens) return null
    report.total = total
    report.estimated = report.inventory.filter(a => ['history', 'peer', 'load'].includes(a.source)).length
    report.weak = report.inventory.some(a => a.state !== 'offline' && a.source === 'load')
  }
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

// Hourly comparisons use the same independent balances as the simulation.
// A more recent restriction from the account list can delay, never accelerate, recovery.
export function capacityMembers(rows, report) {
  if (!report?.inventory) return rows
  const entries = new Map(report.inventory.map(a => [a.id, a]))
  return rows.flatMap(row => {
    const item = entries.get(row.id)
    if (!item || item.state === 'offline') return []
    if (item.state !== 'waiting' || !['ok', 'limited'].includes(row.kind)) return [row]
    return [{ ...row, kind: 'limited', until: Math.max(row.until ?? 0, item.ready * 1000) }]
  })
}

// A deficit before recovery is not evidence of a persistent deficit afterwards.
export function tokenOutlook(report, hours, scenario = 'typical') {
  if (!report?.[scenario]?.length || !report.known) return null
  const end = report.at + hours * 3600
  const trim = list => list.filter(s => s.at < end).map(s => {
    if (s.end <= end) return s
    const fraction = (end - s.at) / (s.end - s.at)
    return { ...s, end, demand: Math.round(s.demand * fraction), gap: Math.round(s.gap * fraction) }
  })
  const steps = trim(report[scenario])
  const complete = report.known === report.eligible
  const first = steps.find(s => s.gap)
  const recovery = report.recoveries[0]
  const last = report.recoveries.at(-1)
  const after = last ? steps.filter(s => s.at >= last) : steps
  const gap = list => list.reduce((sum, s) => sum + s.gap, 0)
  // A step spanning the recovery has no separate before/after totals.
  const overlaps = Boolean(last && steps.some(s => s.at < last && s.end > last && s.gap))
  const afterGap = gap(after)
  const delayed = trim(report.delayed ?? [])
  const sustained = after.some((s, i) => s.gap > 0 && after[i + 1]?.gap > 0)
  return { complete, first, gap: gap(steps), recovery, last, afterGap, overlaps, sustained,
    afterKnown: after.length > 0, delayedGap: gap(delayed), remaining: steps.at(-1)?.remaining,
    demand: steps.reduce((sum, s) => sum + s.demand, 0), steps }
}

// The report has aggregate coverage, not the IDs of the measured accounts.
// Bound how many unmeasured accounts could help instead of adding an invented
// balance or applying a per-account reference to the measured accounts twice.
export function assessTokens(report, hours, members, hourly, scenario = 'typical') {
  const outlook = tokenOutlook(report, hours, scenario)
  if (!outlook) return null
  const missing = report.eligible - report.known
  const result = { ...outlook, missing, status: 'covered' }
  if (!outlook.first) return result
  const temporary = outlook.last && outlook.afterKnown && !outlook.afterGap && !outlook.overlaps
  result.status = temporary ? 'temporary' : 'watch'
  if (outlook.complete) {
    if (outlook.sustained) result.status = 'pressure'
    return result
  }
  if (outlook.sustained) result.status = 'review'
  if (!Number.isSafeInteger(hourly) || hourly <= 0) return result

  const candidates = members.filter(row => row.kind === 'ok' || row.kind === 'limited')
  // Account status refreshes twice as often as the balance report.
  if (candidates.length !== report.eligible) return result
  const bounds = ({ at, end }) => {
    const waiting = report.waiting - report.recoveries.filter(t => t <= at).length
    const ready = report.eligible - report.waiting + report.recoveries.filter(t => t < end).length
    let whole = 0
    let any = 0
    for (const row of candidates) {
      const until = row.kind === 'ok' ? 0 : row.until
      const expires = row.expires ?? Infinity
      if (until <= at * 1000 && expires >= end * 1000 && !quotaBlocked(row.quota, at * 1000)) whole++
      const stop = Math.min(end * 1000, expires)
      if (Math.max(at * 1000, until) < stop && !quotaBlocked(row.quota, stop - 1)) any++
    }
    // Without shared IDs the unavailable sets may overlap, or be disjoint.
    return { fewest: Math.max(0, whole - report.known - waiting),
      most: Math.min(missing, ready, any) }
  }
  let saved = 0
  let residual = 0
  let previous = false
  let direct = true
  for (const step of outlook.steps) {
    const rate = hourly * (step.end - step.at) / 3600
    const { fewest, most } = bounds(step)
    // Conservative case: count only whole intervals and cover gaps as they occur.
    if (step.gap > Math.round(fewest * rate)) direct = false
    // Optimistic case: allow partial availability for the whole interval and
    // let earlier work save known tokens, even across a reset. Idle throughput
    // cannot be banked, and later recovery cannot undo an earlier shortfall.
    saved += Math.min(step.demand, Math.round(most * rate))
    const deficit = Math.max(0, step.gap - saved)
    saved = Math.max(0, saved - step.gap)
    residual += deficit
    const after = deficit > 0 && (!outlook.last || step.at >= outlook.last)
    if (previous && after) result.status = 'pressure'
    previous = after
  }
  result.residual = residual
  if (direct) result.status = 'supported'
  return result
}
