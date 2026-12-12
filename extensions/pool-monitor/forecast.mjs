const hour = 3600
const horizon = 24
const week = 7 * horizon

function quantile(values, q) {
  const sorted = [...values].sort((a, b) => a - b)
  return sorted[Math.max(0, Math.ceil(q * sorted.length) - 1)] ?? 0
}

// Use server wall-clock peers, but advance in elapsed hours across DST boundaries.
function timeline(hours, currentHour, timezone) {
  const clock = new Intl.DateTimeFormat('en-GB', {
    timeZone: timezone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit',
    weekday: 'short', day: '2-digit', month: '2-digit', timeZoneName: 'shortOffset'
  })
  const actual = new Map(hours.map(item => [item.at, item]))
  const first = hours.find(item => item.requests > 0 && item.at < currentHour)
  if (!first) return []
  const series = []
  for (let at = first.at; at <= currentHour + horizon * hour; at += hour) {
    const parts = Object.fromEntries(clock.formatToParts(at * 1000).map(p => [p.type, p.value]))
    const point = actual.get(at)
    series.push({
      at, slot: parts.hour, weekday: parts.weekday, date: parts.month + '-' + parts.day,
      label: parts.month + '-' + parts.day + ' ' + parts.hour + ':' + parts.minute + ' ' + parts.timeZoneName,
      requests: point?.requests ?? 0, tokens: point?.tokens ?? 0
    })
  }
  return series
}

function candidates(series, origin, key) {
  const slots = new Map()
  for (let i = origin - 1; i >= Math.max(0, origin - 8 * week); i--) {
    const point = series[i]
    if (!slots.has(point.slot)) slots.set(point.slot, [])
    slots.get(point.slot).push(point)
  }
  // Compare aligned hours, clipping the influence of one burst via the median.
  const ratios = []
  for (let i = origin - 24; i < origin; i++) {
    const old = series[i - week][key]
    if (old > 0) ratios.push(series[i][key] / old)
  }
  const trend = ratios.length >= 6 ? Math.max(0.6, Math.min(1.8, quantile(ratios, 0.5))) : 1
  return series.slice(origin + 1, origin + 1 + horizon).map(target => {
    const peers = slots.get(target.slot) ?? []
    const weekly = peers.filter(p => p.weekday === target.weekday).map(p => p[key])
    const recent = peers.slice(0, 7).map(p => p[key])
    const base = quantile(weekly.length ? weekly : recent, 0.5)
    let smooth = recent.at(-1) ?? 0
    for (const value of recent.reverse()) smooth = 0.45 * value + 0.55 * smooth
    return [base, smooth, base * trend, weekly[0] ?? base]
  })
}

function fit(series, key, current) {
  const loss = [0, 0, 0, 0]
  const errors = []
  const bySlot = new Map()
  let baseline = 0
  let volume = 0
  const rounds = Math.min(28, Math.floor((current - 2 * week) / (horizon + 1)))
  // Walk forward in disjoint 24-hour blocks. At origin T only data before T
  // can affect weights or predictions; the open hour T is never a target input.
  for (let round = rounds; round >= 0; round--) {
    const origin = current - round * (horizon + 1)
    const guesses = candidates(series, origin, key)
    const floor = Math.max(1, Math.min(...loss) * 0.1)
    const weights = loss.map(value => 1 / (value + floor) ** 2)
    const weight = weights.reduce((a, b) => a + b)
    const next = guesses.map(models =>
      Math.round(models.reduce((total, value, i) => total + weights[i] * value, 0) / weight))
    if (round === 0) {
      const margins = next.map((_, i) => {
        const bucket = bySlot.get(series[current + i + 1].slot)
        return quantile(bucket?.length >= 10 ? bucket : errors, 0.8)
      })
      return {
        next, margins, total: next.reduce((a, b) => a + b, 0),
        error: volume ? errors.reduce((a, b) => a + b, 0) / volume : null,
        baseline: volume ? baseline / volume : null
      }
    }
    const block = loss.map(() => 0)
    guesses.forEach((models, i) => {
      const point = series[origin + i + 1]
      const actual = point[key]
      const error = Math.abs(next[i] - actual)
      baseline += Math.abs(models[0] - actual)
      volume += actual
      errors.push(error)
      if (!bySlot.has(point.slot)) bySlot.set(point.slot, [])
      bySlot.get(point.slot).push(error)
      models.forEach((value, j) => { block[j] += Math.abs(value - actual) })
    })
    block.forEach((sum, j) => { loss[j] = loss[j] * 0.85 + sum })
  }
}

export function forecast(hours, currentHour, timezone) {
  const series = timeline(hours, currentHour, timezone)
  const current = series.length - horizon - 1
  const recent = series.slice(Math.max(0, current - 4 * week), current)
  const active = new Set(recent.filter(p => p.requests > 0).map(p => p.date)).size
  if (current < 4 * week || active < 14 || !recent.slice(-week).some(p => p.requests)) {
    return { ready: false, active }
  }
  const requests = fit(series, 'requests', current)
  const tokens = fit(series, 'tokens', current)
  const unusual = ['requests', 'tokens'].some(key => {
    const sum = end => series.slice(end - 24, end).reduce((n, point) => n + point[key], 0)
    const base = quantile([1, 2, 3].map(n => sum(current - n * week)), 0.5)
    return sum(current) > base * 2 || sum(current) < base * 0.35
  })
  const slots = series.slice(current + 1).map(({ at, label, slot }) => ({ at, label, slot }))
  return { ready: true, active, requests, tokens, slots, unusual }
}

export function capacity(plan, rows, limits) {
  if (!plan.ready) return { status: '样本不足' }
  const metrics = ['requests', 'tokens'].filter(key => Number.isSafeInteger(limits[key]) && limits[key] > 0)
  if (!metrics.length) return { status: '尚未设置单号小时容量' }
  const slots = plan.slots.map(({ at, label }, i) => {
    const viable = rows.filter(row => row.kind !== 'off' && (!row.expires || row.expires >= (at + hour) * 1000))
    const available = viable.filter(row => row.kind === 'ok' ||
      (row.kind === 'limited' && row.until <= at * 1000)).length
    const gaps = metrics.map(key => ({
      key,
      shortage: Math.max(0, plan[key].next[i] - viable.length * limits[key]),
      risk: Math.max(0, plan[key].next[i] + plan[key].margins[i] - available * limits[key])
    }))
    return { label, available, gaps, short: gaps.some(g => g.shortage), risk: gaps.some(g => g.risk) }
  })
  const shortage = slots.filter(slot => slot.short)
  const risks = slots.filter(slot => slot.risk)
  let status = '预计容量充足'
  if (plan.unusual) status = '近期用量异常，需复核'
  else if (shortage.length >= 3) status = '多时段缺口，需复核容量'
  else if (shortage.length) status = '短时缺口，继续观察'
  else if (risks.length) status = '峰值余量偏低'
  return { status, slots, hoursShort: shortage.length, hoursAtRisk: risks.length }
}
