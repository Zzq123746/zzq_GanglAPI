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

export function capacity(plan, rows, limits, horizon = 24) {
  if (!plan.ready) return { status: plan.status }
  const metrics = ['requests', 'tokens'].filter(key => Number.isSafeInteger(limits[key]) && limits[key] > 0)
  if (!metrics.length) return { status: '尚未设置单号小时容量' }
  const slots = plan.slots.slice(0, horizon).map(({ at, label }, i) => {
    const viable = rows.filter(row => row.kind !== 'off' && (!row.expires || row.expires >= (at + hour) * 1000))
    const available = viable.filter(row => row.kind === 'ok' ||
      (row.kind === 'limited' && row.until <= at * 1000)).length
    const gaps = metrics.map(key => ({
      key,
      shortage: Math.max(0, plan[key].p90[i] - viable.length * limits[key]),
      risk: Math.max(0, plan[key].p90[i] - available * limits[key])
    }))
    return { label, available, gaps, short: gaps.some(g => g.shortage), risk: gaps.some(g => g.risk) }
  })
  const hoursShort = slots.filter(slot => slot.short).length
  const hoursAtRisk = slots.filter(slot => slot.risk).length
  let status = '预计容量充足'
  if (plan.confidence === 'low') status = '低置信度，仅供观察'
  else if (hoursShort >= 3) status = '多时段缺口，需复核容量'
  else if (hoursShort) status = '短时缺口，继续观察'
  else if (hoursAtRisk) status = '可用容量偏低'
  return { status, slots, hoursShort, hoursAtRisk }
}
