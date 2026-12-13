import { forecast, capacity } from './forecast.mjs'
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
let view = 'health'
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
  for (const label of [current.hourly ? '时段' : '日期', '请求', 'Token']) header.append(node('th', label))
  for (const day of [...current.days].reverse()) {
    const row = table.insertRow()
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
let quantile = 'p90'

function showCapacity() {
  const result = capacity(plan, members, limits, horizon)
  const decision = $('#decision')
  decision.replaceChildren(node('strong', result.status))
  if (!plan.ready) return
  const point = plan.slots[selectedHour]
  $('#reading').textContent = point.label + ' · ' + short(plan.requests[quantile][selectedHour]) +
    ' 请求 · ' + short(plan.tokens[quantile][selectedHour]) + ' Token'
  for (const [i, button] of [...$('.chart').children].entries()) {
    button.setAttribute('aria-pressed', i === selectedHour)
    button.classList.toggle('warn', Boolean(result.slots?.[i].risk))
  }
  if (!result.slots) return
  const slot = result.slots[selectedHour]
  decision.append(node('small', 'P90 风险 ' + result.hoursAtRisk + ' 小时 · 全部恢复后仍不足 ' +
    result.hoursShort + ' 小时 · 预计可用 ' + slot.available + ' 个'))
  const detail = slot.gaps.map(g => (g.key === 'requests' ? '请求 ' : 'Token ') + short(g.risk))
  decision.append(node('small', '所选时段 P90 缺口 · ' + detail.join(' · ')))
}

function drawChart() {
  const series = plan[metric]
  const values = series[quantile].slice(0, horizon)
  const peak = Math.max(...values)
  selectedHour = values.indexOf(peak)
  const totals = node('div')
  totals.className = 'metrics'
  for (const [key, name] of [['requests', '请求'], ['tokens', 'Token']]) {
    const total = plan[key][quantile].slice(0, horizon).reduce((a, b) => a + b, 0)
    const switcher = node('button')
    switcher.append(node('small', name + ' · ' + horizon + 'h 合计'), node('b', short(total)))
    switcher.title = '逐小时 ' + quantile.toUpperCase() + ' 之和 · ' + number(total)
    switcher.setAttribute('aria-pressed', key === metric)
    switcher.onclick = () => {
      metric = key
      drawChart()
      $('.metrics button[aria-pressed=true]').focus({ preventScroll: true })
    }
    totals.append(switcher)
  }
  const chart = node('div')
  chart.className = 'chart'
  chart.style.gridTemplateColumns = 'repeat(' + horizon + ', minmax(0, 1fr))'
  values.forEach((value, i) => {
    const column = node('button')
    const bar = node('i')
    bar.style.height = Math.max(2, Math.round(value / (peak || 1) * 51)) + 'px'
    column.title = plan.slots[i].label + ' · ' + number(value) + (metric === 'tokens' ? ' Token' : ' 请求')
    column.setAttribute('aria-label', column.title)
    const label = horizon < 24 || i % 3 === 0 ? plan.slots[i].slot : ''
    column.append(bar, node('small', label))
    column.onclick = () => {
      selectedHour = i
      showCapacity()
    }
    chart.append(column)
  })
  const reading = node('small')
  reading.id = 'reading'
  const percent = n => n == null ? '暂无' : (n * 100).toFixed(1) + '%'
  const score = node('small', series.tested ? 'WAPE ' + percent(series.wape) + ' · 基线 ' +
    percent(series.baseline_wape) + ' · P90 覆盖率 ' + percent(series.coverage90) : '尚无完整回测，分位数未校准')
  score.title = '回测 ' + number(series.tested) + ' 小时 · WAPE 为绝对误差之和 / 实际总量，越低越好'
  $('#outlook').replaceChildren(totals, chart, reading, score)
  showCapacity()
}

function showForecast() {
  plan = forecast(pool.forecast, data.history.current_hour, data.history.timezone)
  const stages = { empty: '待采样', idle: '近期空闲', live: '短时估计', daily: '日周期',
    weekly: '周周期', ensemble: '组合模型' }
  const levels = { low: '低', medium: '中', high: '高' }
  $('#model').hidden = !plan.stage
  $('#signal').textContent = pool.anomaly === 'spike' ? '上小时请求量突增' :
    pool.anomaly === 'drop' ? '上小时请求量骤降，请核对用量日志' : ''
  $('#selectors').hidden = $('#limits').hidden = !plan.ready
  if (plan.stage) {
    $('#model strong').textContent = stages[plan.stage] + ' · ' + levels[plan.confidence] + '置信度'
    $('#model strong').className = plan.confidence === 'low' ? 'limited' : ''
    $('#model small').textContent = '样本 ' + number(plan.sample_hours) + 'h · 活跃 ' + number(plan.active_hours) + 'h'
  }
  if (plan.ready) drawChart()
  else {
    $('#outlook').replaceChildren()
    showCapacity()
  }
}

for (const group of $('#selectors').children) {
  for (const button of group.children) {
    button.setAttribute('aria-pressed', button.hasAttribute('aria-pressed'))
    button.onclick = () => {
      if (group.id === 'horizon') horizon = Number(button.dataset.value)
      else quantile = button.dataset.value
      for (const item of group.children) item.setAttribute('aria-pressed', item === button)
      drawChart()
    }
  }
}

function showPlatform() {
  pool = data.history.platforms.find(item => item.platform === platform.value)
  const all = data.snapshot.rows.filter(row => row.platform === platform.value)
  members = all.filter(row => row.stats)
  const available = pool.available == null ? '' : ' · 可用 ' + pool.available
  $('#coverage').textContent = '覆盖 ' + members.length + '/' + all.length + available + ' · ' + data.history.timezone
  $('#coverage').title = '统计范围' + available + ' · ' + data.history.timezone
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
    view = 'health'
    lastScope = null
    reports = null
    return
  }
  update()
}

for (const button of $('#tabs').children) {
  button.onclick = () => {
    view = button.dataset.view
    update()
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
