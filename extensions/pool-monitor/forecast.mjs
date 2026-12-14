import { quotaBlocked } from './quota.mjs'

const hour = 3600
const quantiles = ['p50', 'p80', 'p90', 'p95']
const nonnegative = n => Number.isSafeInteger(n) && n >= 0
const ratio = n => n === null || (Number.isFinite(n) && n >= 0 && Number.isFinite(n * 100))

function series(raw) {
  if (!raw || !nonnegative(raw.tested) || !ratio(raw.wape) || !ratio(raw.baseline_wape) ||
      !ratio(raw.coverage90) || raw.coverage90 > 1) return null
  const weights = raw.weights
  if (!weights || typeof weights !== 'object' || Array.isArray(weights) ||
      Object.values(weights).some(n => !Number.isFinite(n) || n < 0 || n > 1)) return null
  const result = { tested: raw.tested, wape: raw.wape, baseline_wape: raw.baseline_wape,
    coverage90: raw.coverage90, weights }
  let previous
  for (const key of quantiles) {
    const points = raw[key]
    if (!Array.isArray(points) || points.length !== 24 ||
        !points.every((n, i) => nonnegative(n) && (!previous || n >= previous[i])) ||
        !nonnegative(points.reduce((a, b) => a + b, 0))) return null
    result[key] = points
    previous = points
  }
  if (raw.learned === true) result.learned = true
  const recent = raw.recent
  if (raw.tested >= 24 && recent && ['p50', 'p90'].every(k =>
    Array.isArray(recent[k]) && recent[k].length === 24 && recent[k].every(nonnegative) &&
    nonnegative(recent[k].reduce((a, b) => a + b, 0))) &&
      recent.p90.every((n, i) => n >= recent.p50[i])) {
    result.recent = { p50: recent.p50, p90: recent.p90 }
  }
  return result
}

// Forecasts are optional: an older server or one bad prediction must not hide usage reports.
export function checkedForecast(raw) {
  if (raw == null) return null
  const { sample_hours, active_hours, stage, confidence } = raw
  if (!nonnegative(sample_hours) || !nonnegative(active_hours) || active_hours > sample_hours ||
      !['empty', 'idle', 'live', 'daily', 'weekly', 'ensemble'].includes(stage) ||
      !['low', 'medium', 'high'].includes(confidence)) return { invalid: true }
  const model = { sample_hours, active_hours, stage, confidence }
  if (stage === 'empty' || stage === 'idle') return model
  const requests = series(raw.requests)
  const tokens = series(raw.tokens)
  return requests && tokens ? { ...model, requests, tokens } : { invalid: true }
}

export function forecast(raw, currentHour, timezone) {
  const model = checkedForecast(raw)
  if (!model) return { ready: false, status: '需更新 GanglAPI 服务端' }
  if (model.invalid) return { ready: false, status: '预测数据异常，等待重新同步' }
  if (!model.requests) {
    return { ...model, ready: false, status: model.stage === 'idle' ? '近期无活跃用量' : '暂无完整小时样本' }
  }
  const clock = new Intl.DateTimeFormat('en-GB', {
    timeZone: timezone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit',
    day: '2-digit', month: '2-digit', timeZoneName: 'shortOffset'
  })
  const makeSlots = start => model.requests.p50.map((_, i) => {
    const at = currentHour + (i + start) * hour
    const p = Object.fromEntries(clock.formatToParts(at * 1000).map(part => [part.type, part.value]))
    const end = Object.fromEntries(clock.formatToParts((at + hour) * 1000).map(part => [part.type, part.value]))
    return { at, slot: p.hour, end: end.hour + ':' + end.minute, label: p.month + '-' + p.day + ' ' + p.hour + ':' + p.minute + ' ' + p.timeZoneName }
  })
  return { ...model, ready: true, slots: makeSlots(1), past: makeSlots(-24) }
}

export function chartSeries(plan, metric, quantile, horizon, hours, backtest) {
  const slots = backtest ? plan.past : plan.slots.slice(0, horizon)
  const series = plan[metric]
  const readings = new Map(hours.map(h => [h.at, h[metric]]))
  const oldest = plan.past.at(-1).at - (plan.sample_hours - 1) * hour
  const actual = slots.map(({ at }) => {
    const ref = backtest ? at : at - 24 * hour
    if (ref < oldest || ref > plan.past.at(-1).at) return null
    return readings.get(ref) ?? 0
  })
  const values = backtest ? series.recent.p50 : series[quantile].slice(0, horizon)
  const upper = backtest ? series.recent.p90 : series.p90.slice(0, horizon)
  const selected = backtest ? actual.map((n, i) => Math.abs(n - values[i])) : values
  return { actual, values, slots, upper, focus: selected.indexOf(Math.max(...selected)) }
}

// Compare against observed busy hours, without assuming the pool was saturated.
// Slice by platform and authorization in readHistory before deriving references.
export function capacityReference(hours = [], currentHour, timezone, manual = {}) {
  const day = new Intl.DateTimeFormat('en-CA', { timeZone: timezone, dateStyle: 'short' })
  const recent = hours.filter(h => h.at < currentHour && h.at >= currentHour - 28 * 24 * hour &&
    h.requests > 0 && Number.isSafeInteger(h.active) && h.active > 0 && h.active <= h.requests)
  const limits = {}
  const sources = {}
  const samples = {}
  for (const key of ['requests', 'tokens']) {
    const valid = recent.filter(h => h[key] > 0)
    const days = new Set(valid.map(h => day.format(h.at * 1000))).size
    samples[key] = { hours: valid.length, days }
    if (Number.isSafeInteger(manual[key]) && manual[key] > 0) {
      limits[key] = manual[key]
      sources[key] = 'manual'
    } else if (valid.length >= 24 && days >= 3 && valid.some(h => h.at >= currentHour - 7 * 24 * hour)) {
      // Select the busiest fifth by pool traffic, then use the median so
      // a single unusual hour cannot set the reference for the entire pool.
      const busy = valid.sort((a, b) => b[key] - a[key]).slice(0, Math.ceil(valid.length / 5))
      const rates = busy.map(h => h[key] / h.active).sort((a, b) => a - b)
      const mid = Math.floor(rates.length / 2)
      limits[key] = Math.max(1, Math.floor((rates[mid] + rates[Math.floor((rates.length - 1) / 2)]) / 2))
      sources[key] = 'history'
      samples[key].busy = busy.length
    }
  }
  return { limits, sources, samples }
}

export function capacity(plan, rows, limits, horizon = 24, quantile = 'p90') {
  if (!plan.ready) return { status: plan.status }
  const metrics = ['requests', 'tokens'].filter(key => Number.isSafeInteger(limits[key]) && limits[key] > 0)
  const slots = plan.slots.slice(0, horizon).map(({ at, label }, i) => {
    // Count only whole hours of service. A 503 pause, error or manual stop
    // needs a fresh server status, even in the all-limits-lifted scenario.
    const viable = rows.filter(row => (row.kind === 'ok' || row.kind === 'limited') &&
      !quotaBlocked(row.quota, at * 1000) &&
      (row.expires == null || row.expires >= (at + hour) * 1000))
    const normal = viable.filter(row => row.kind === 'ok').length
    const recovered = viable.filter(row => row.kind === 'limited' && row.until <= at * 1000).length
    const available = normal + recovered
    const gaps = metrics.map(key => ({
      key,
      shortage: Math.max(0, plan[key][quantile][i] - viable.length * limits[key]),
      risk: Math.max(0, plan[key][quantile][i] - available * limits[key])
    }))
    const required = metrics.length ? Math.max(...metrics.map(key => Math.ceil(plan[key][quantile][i] / limits[key]))) : null
    const noSupply = available === 0 && (plan.requests[quantile][i] > 0 || plan.tokens[quantile][i] > 0)
    const short = gaps.some(g => g.shortage) || (noSupply && viable.length === 0)
    return { label, available, recovered, normal, potential: viable.length, required, gaps, short,
      risk: noSupply || gaps.some(g => g.risk), noSupply }
  })
  const hoursShort = slots.filter(slot => slot.short).length
  const hoursAtRisk = slots.filter(slot => slot.risk).length
  const first = slots.find(slot => slot.risk)
  const sustained = slots.find((slot, i) => slot.short && slots[i + 1]?.short)
  return { slots, hoursShort, hoursAtRisk, first, sustained, metrics }
}
