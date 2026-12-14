import { forecast, capacity, chartSeries } from './forecast.mjs'
import { buildReports, reportCSV, hourlyReport } from './reports.mjs'
import { limitKey } from './automation.mjs'

const $ = selector => document.querySelector(selector)
const number = n => n.toLocaleString('zh-CN')
const short = n => n.toLocaleString('zh-CN', { notation: 'compact', maximumFractionDigits: 1 })
const platform = $('#platform')
const period = $('#period')
const cycle = $('#cycle')
let data
let reports
let pool
let metric = 'requests'
let selectedHour = 0
let view
let plan
let members
let limits = {}
let lastScope

function node(tag, text) {
  const el = document.createElement(tag)
  el.textContent = text
  return el
}

function metrics(requests, tokens, prefix = '') {
  const row = node('div')
  row.className = 'metrics'
  for (const [name, value] of [['请求', requests], ['Token', tokens]]) {
    const metric = node('div')
    const amount = node('b', short(value))
    amount.title = number(value)
    metric.append(node('small', prefix + name), amount)
    row.append(metric)
  }
  return row
}

function report() {
  const current = reports[cycle.value][period.selectedIndex]
  return cycle.value === 'daily' ?
    hourlyReport(current, pool.hours, data.history.current_hour, data.history.timezone) : current
}

function showPeriod() {
  const current = report()
  const note = current.end === data.history.today ? '进行中' : current.partial ? '部分周期' : '已结束'
  $('#summary').replaceChildren(metrics(current.requests, current.tokens),
    node('small', note + (current.hourly ? ' · 小时请求峰值 ' : ' · 单日请求峰值 ') +
      number(current.peakRequests) + ' · ' + (current.hourly ? current.peakDate.slice(11) : current.peakDate)))
  const closed = pool.closed?.find(r => r.kind === cycle.value && r.start === current.start && r.end === current.end)
  if (closed && !current.hourly) {
    const at = new Date(closed.peak_at * 1000).toLocaleString('zh-CN', {
      timeZone: data.history.timezone, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
    })
    $('#summary').append(node('small', '小时请求峰值 ' + number(closed.peak_requests) + ' · ' + at))
  }
  const table = node('table')
  const header = table.createTHead().insertRow()
  const body = table.createTBody()
  for (const label of [current.hourly ? '时段' : '日期', '请求', 'Token']) header.append(node('th', label))
  for (const day of [...current.days].reverse()) {
    const row = body.insertRow()
    row.insertCell().textContent = current.hourly ? day.date.slice(11) + (day.partial ? ' *' : '') : day.date
    row.insertCell().textContent = number(day.requests)
    row.insertCell().textContent = number(day.tokens)
  }
  $('#detail').replaceChildren(table)
}

function showCycle() {
  const last = period.value
  period.replaceChildren(...reports[cycle.value].map(item => {
    const range = item.start === item.end ? item.start : item.start + ' 至 ' + item.end.slice(5)
    return new Option(range, item.start)
  }))
  if ([...period.options].some(option => option.value === last)) period.value = last
  showPeriod()
}

let horizon = 24
let backtest = false
let plotted
let risk
const percent = n => n == null ? '暂无' : (n * 100).toFixed(1) + '%'

function showCapacity() {
  risk = data.snapshot.verified ? capacity(plan, members, limits, horizon) : null
  $('#capacity summary span').textContent = !risk ? '请更新服务端核实可用数量' :
    !risk.slots ? '未设单号上限，暂无法判断' :
      plan.confidence === 'low' ? '预测不稳定，仅供参考' :
        risk.hoursAtRisk ? '高需求时可能有 ' + risk.hoursAtRisk + ' 小时不够' : '预计够用（按高需求）'
  $('#capacity').classList.toggle('caution', Boolean(risk?.hoursAtRisk))
  const decision = $('#decision')
  decision.replaceChildren()
  if (risk?.slots) {
    decision.append(node('small', '按高需求（P90）和已填写的上限估算，' + risk.hoursAtRisk + ' 小时可能不够，全部恢复后仍有 ' +
      risk.hoursShort + ' 小时不足。'))
    const slot = risk.slots[selectedHour]
    const detail = slot.gaps.filter(g => g.risk).map(g => short(g.risk) + (g.key === 'requests' ? ' 次请求' : ' Token'))
    decision.append(node('small', slot.label.split(' GMT')[0] + ' 预计可用 ' + slot.available + ' 个号，' +
      (slot.risk ? '还差 ' + detail.join(' / ') : '预计够用')))
  } else if (risk) {
    decision.append(node('small', '填写一个账号每小时能稳定处理的请求次数或 Token 数量，至少填一项。'))
  }
  for (const [i, button] of [...$('.chart').children].entries()) {
    button.classList.toggle('warn', Boolean(risk?.slots?.[i].risk))
  }
}

function selectHour(i) {
  selectedHour = i
  const { slots, actual, values } = plotted
  const delta = values[i] - actual[i]
  const reading = $('#reading')
  const when = slots[i].label.split(' GMT')[0]
  const unit = metric === 'requests' ? ' 次' : ' Token'
  reading.replaceChildren(node('span', when + '–' + slots[i].end), node('b', '预计 ' + short(values[i]) + unit))
  if (actual[i] != null) reading.append(node('span', (backtest ? '实际 ' : '前一天 ') + short(actual[i]) + unit))
  if (backtest) {
    const label = node('b', delta === 0 ? '吻合' : (delta > 0 ? '高估 ' : '低估 ') + short(Math.abs(delta)))
    label.className = delta < 0 ? 'under' : ''
    reading.append(label)
  } else {
    $('#scenario').textContent = when + ' 高需求估计为 ' + number(plotted.upper[i]) + unit + '（P90）。'
  }
  for (const [index, button] of [...$('.chart').children].entries()) {
    button.setAttribute('aria-pressed', index === i)
  }
  $('#cursor').style.left = ((i + 0.5) * 100 / slots.length) + '%'
  $('#cursor i').style.top = (100 - 100 * values[i] / plotted.top) + '%'
  if (!backtest) showCapacity()
}

function plotLines() {
  const { slots, actual, values } = plotted
  const max = Math.max(1, ...values, ...actual)
  const step = 10 ** Math.floor(Math.log10(max))
  plotted.top = Math.ceil(max / step * 2) * step / 2
  const area = node('div')
  area.className = 'plot'
  const axis = node('div')
  axis.className = 'axis'
  for (const v of [plotted.top, plotted.top / 2, 0]) axis.append(node('small', short(v)))
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('viewBox', '0 0 400 100')
  svg.setAttribute('preserveAspectRatio', 'none')
  svg.setAttribute('aria-hidden', 'true')
  const points = list => list.map((v, i) => v == null ? null :
    ((i + 0.5) * 400 / slots.length) + ',' + (100 - v / plotted.top * 100)).filter(Boolean)
  function path(kind, vertices, close = false) {
    if (!vertices.length) return
    const line = document.createElementNS(svg.namespaceURI, 'path')
    line.setAttribute('class', kind)
    line.setAttribute('d', 'M' + vertices.join(' L') + (close ? ' Z' : ''))
    svg.append(line)
  }
  if (slots.length === 1) {
    for (const [name, series] of [['past', actual], ['curve', values]]) {
      if (series[0] == null) continue
      const y = 100 - series[0] / plotted.top * 100
      path(name, ['100,' + y, '300,' + y])
    }
  } else {
    const edge = 200 / slots.length
    path('fill', [edge + ',100', ...points(values), (400 - edge) + ',100'], true)
    path('past', points(actual))
    path('curve', points(values))
  }
  const cursor = node('div')
  cursor.id = 'cursor'
  cursor.append(node('i'))
  const buttons = node('div')
  buttons.className = 'chart'
  slots.forEach(({ label, slot }, i) => {
    const button = node('button')
    const tick = slots.length <= 6 || i % (slots.length === 24 ? 3 : 2) === 0
    button.append(node('small', tick ? slot : ''))
    button.title = label + ' · ' + number(values[i]) + (metric === 'tokens' ? ' Token' : ' 请求')
    button.setAttribute('aria-label', button.title)
    button.onfocus = button.onclick = button.onmousemove = () => {
      if (selectedHour !== i) selectHour(i)
    }
    buttons.append(button)
  })
  area.append(axis, svg, cursor, buttons)
  return area
}

function showQuality() {
  const series = plan[metric]
  const stages = { live: '短时估计', daily: '日周期', weekly: '周周期', ensemble: '组合模型' }
  const poor = plan.confidence === 'low' || series.wape > 0.4 || series.coverage90 == null || series.coverage90 < 0.8
  $('#quality').classList.toggle('caution', poor)
  $('#quality summary strong').textContent = '预测准吗？'
  $('#quality summary span').textContent = series.wape == null ? '样本较少，仅供参考' :
    (poor ? '谨慎参考 · ' : '') + '历史误差 ' + percent(series.wape)
  const model = $('#model')
  model.replaceChildren()
  if (backtest) {
    model.append(node('small', '用更早的记录模拟最近 24 小时，再和实际用量对比。'))
  } else {
    const detail = node('strong')
    detail.id = 'scenario'
    model.append(detail, node('small', '常规用量取每小时的中间值（P50）。偏高、高需求和极高需求分别对应 P80、P90 和 P95。'))
  }
  if (series.wape != null) {
    model.append(node('small', '回看 ' + number(series.tested) + ' 小时，常规预测每小时与实际相差的数量相加，占实际总量的 ' +
      percent(series.wape) + '，越低越准。'))
  }
  if (series.coverage90 != null) {
    model.append(node('small', '过去有 ' + percent(series.coverage90) + ' 的回测时段，实际用量没有超过高需求估计。'))
  }
  model.append(node('small', (series.learned ? '回归加权' : stages[plan.stage]) +
    ' · 历史 ' + number(plan.sample_hours) + ' 小时 · 有请求 ' + number(plan.active_hours) + ' 小时'),
    node('small', data.history.timezone + ' · 基准预测误差 ' + percent(series.baseline_wape)))
}

function drawChart() {
  const quantile = $('#quantile').value
  plotted = chartSeries(plan, metric, quantile, horizon, pool.hours, backtest)
  $('#compare').setAttribute('aria-pressed', backtest)
  $('#compare').textContent = backtest ? '返回预测' : '回看24h'
  $('#horizon').hidden = $('#quantile').hidden = $('#capacity').hidden = backtest
  $('#replay').hidden = !backtest
  const totals = node('div')
  totals.className = 'metrics'
  for (const [key, name] of [['requests', '请求'], ['tokens', 'Token']]) {
    const group = backtest ? plan[key].recent.p50 : plan[key][quantile].slice(0, horizon)
    const total = group.reduce((a, b) => a + b, 0)
    const switcher = node('button')
    switcher.append(node('small', (backtest ? '24 小时预测' : horizon + ' 小时预计') + name + '量'), node('b', short(total)))
    switcher.title = '逐小时 ' + (backtest ? 'P50' : quantile.toUpperCase()) + ' 之和 · ' + number(total)
    switcher.setAttribute('aria-pressed', key === metric)
    switcher.onclick = () => {
      metric = key
      drawChart()
      $('#outlook button[aria-pressed=true]').focus({ preventScroll: true })
    }
    totals.append(switcher)
  }
  const legend = node('div')
  legend.className = 'legend'
  legend.append(node('span', backtest ? '模拟预测' : '预计用量'))
  if (plotted.actual.some(v => v != null)) legend.append(node('span', backtest ? '实际用量' : '前一天同期'))
  const range = node('small', plotted.slots[0].label.slice(6, 11) + '–' + plotted.slots.at(-1).end)
  range.title = data.history.timezone
  legend.append(range)
  const headline = node('div')
  headline.className = 'headline'
  const focus = plotted.focus
  const unit = metric === 'requests' ? ' 次请求' : ' Token'
  const when = plotted.slots[focus].label.split(' GMT')[0]
  const peak = plotted.values[focus]
  headline.textContent = backtest ? '偏差最大在 ' + when : horizon === 1 ? when + ' 起一小时预计 ' + short(peak) + unit :
    '预计 ' + when + ' 最忙，约 ' + short(peak) + unit
  if (!backtest && plotted.values.every(n => n === peak) && horizon > 1) {
    headline.textContent = '预计每小时约 ' + short(peak) + unit
  }
  const reading = node('div')
  reading.id = 'reading'
  $('#outlook').replaceChildren(totals, headline, legend, plotLines(), reading)
  if (backtest) {
    const volume = plotted.actual.reduce((a, b) => a + b, 0)
    const missed = plotted.actual.filter((n, i) => n > plotted.upper[i]).length
    const error = plotted.values.reduce((sum, n, i) => sum + Math.abs(plotted.actual[i] - n), 0)
    const summary = node('p', '实际合计 ' + short(volume) + unit + ' · 误差 ' +
      percent(volume ? error / volume : null) + ' · ' + missed + ' 小时超过高需求估计')
    summary.className = 'comparison'
    $('#outlook').append(summary)
  }
  showQuality()
  selectHour(plotted.focus)
}

function showForecast() {
  plan = forecast(pool.forecast, data.history.current_hour, data.history.timezone)
  $('#signal').textContent = pool.anomaly === 'spike' ? '上小时请求突增' :
    pool.anomaly === 'drop' ? '上小时请求骤降' : ''
  $('#selectors').hidden = $('#quality').hidden = $('#capacity').hidden = !plan.ready
  if (!plan.ready) {
    backtest = false
    $('#outlook').replaceChildren(node('p', plan.status))
    return
  }
  $('#compare').hidden = !plan.requests.recent || !plan.tokens.recent
  if ($('#compare').hidden) backtest = false
  drawChart()
}

$('#compare').onclick = () => {
  backtest = !backtest
  drawChart()
}
$('#quantile').onchange = drawChart
for (const button of $('#horizon').children) {
  button.onclick = () => {
    horizon = Number(button.dataset.value)
    for (const item of $('#horizon').children) item.setAttribute('aria-pressed', item === button)
    drawChart()
  }
}

function showPlatform() {
  pool = data.history.platforms.find(item => item.platform === platform.value)
  const all = data.snapshot.rows.filter(row => row.platform === platform.value)
  members = all.filter(row => row.stats)
  const available = members.filter(row => row.kind === 'ok').length
  $('#coverage').textContent = data.snapshot.verified ?
    (members.length === all.length ? '可用 ' : '统计范围内可用 ') + available + ' / ' + members.length :
    '可用数待核实，请更新服务端'
  $('#coverage').title = '覆盖 ' + members.length + '/' + all.length + ' · ' + data.history.timezone
  $('#signal').hidden = view !== 'forecast'
  reports = buildReports({ ...data.history, days: pool.days })
  const scope = limitKey(data.config.origin, pool.platform)
  if (scope !== lastScope) {
    lastScope = scope
    limits = data.limits[scope] ?? {}
    for (const key of ['requests', 'tokens']) $('#' + key).value = limits[key] ?? ''
  }
  if (view === 'reports') showCycle()
  else showForecast()
}

function update() {
  const { history, snapshot } = data
  const health = view === 'health'
  for (const btn of $('#tabs').children) btn.setAttribute('aria-pressed', btn.dataset.view === view)
  $('#health').hidden = !health
  $('#analytics').hidden = health
  const ready = Boolean(history && !history.error && !data.error)
  $('#interval').textContent = health ? '每 5 分钟刷新' : '用量每小时刷新'
  $('#updated').textContent = health || ready ?
    '更新于 ' + new Date(health ? snapshot.updated : history.updated).toLocaleString('zh-CN') : ''
  $('#notice').textContent = ready ? '' : data.error ? '状态同步失败，统计已暂停' :
    history?.error || '暂无可统计账号。请检查服务端版本和「读取账户用量与费用统计」权限。'
  $('#tools').hidden = !ready
  $('#forecast').hidden = !ready || view !== 'forecast'
  $('#reports').hidden = !ready || view !== 'reports'
  if (!ready) {
    reports = null
    for (const id of ['platform', 'period', 'detail', 'summary', 'outlook', 'decision']) $('#' + id).replaceChildren()
    return
  }
  if (health) return
  const last = platform.value
  platform.replaceChildren(...history.platforms.map(item => new Option(item.platform, item.platform)))
  if (history.platforms.some(item => item.platform === last)) platform.value = last
  showPlatform()
}

export function renderAnalytics(state) {
  data = state
  if (!state.config) {
    view = undefined
    backtest = false
    lastScope = null
    reports = null
    return
  }
  view ??= state.history?.platforms?.length ? 'forecast' : 'health'
  update()
}

for (const button of $('#tabs').children) {
  button.onclick = () => {
    view = button.dataset.view
    $('#analytics').scrollTop = 0
    update()
  }
}
for (const detail of document.querySelectorAll('#forecast details')) {
  detail.ontoggle = () => {
    if (detail.open) detail.scrollIntoView({ block: 'nearest' })
  }
}
for (const key of ['requests', 'tokens']) {
  const input = $('#' + key)
  input.oninput = () => {
    if (!$('#requests').checkValidity() || !$('#tokens').checkValidity()) {
      $('#decision').textContent = '小时容量需填入正整数，或留空'
      return
    }
    limits = {}
    for (const id of ['requests', 'tokens']) {
      if ($('#' + id).value) limits[id] = $('#' + id).valueAsNumber
    }
    chrome.storage.local.set({ [lastScope]: limits })
    data.limits[lastScope] = limits
    showCapacity()
    $('#capacity').scrollIntoView({ block: 'nearest' })
  }
}
platform.onchange = showPlatform
cycle.onchange = () => {
  period.replaceChildren()
  showCycle()
}
period.onchange = showPeriod
$('#download').onclick = () => {
  const item = report()
  const blob = new Blob([reportCSV(item)], { type: 'text/csv;charset=utf-8' })
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download = 'GanglAPI-' + platform.value + '-' + cycle.value + '-' + item.start + '.csv'
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 10000)
}
