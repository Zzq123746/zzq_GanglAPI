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
    node('small', note + ' · 请求峰值 ' + number(current.peakRequests) + ' · ' + (current.hourly ? current.peakDate.slice(11) : current.peakDate)))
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

function showCapacity() {
  const result = capacity(plan, members, limits)
  const decision = $('#decision')
  decision.replaceChildren(node('strong', result.status))
  if (!plan.ready) return
  const point = plan.slots[selectedHour]
  $('#reading').textContent = point.label + ' · ' + number(plan.requests.next[selectedHour]) +
    ' 请求 · ' + short(plan.tokens.next[selectedHour]) + ' Token'
  for (const [i, button] of [...$('.chart').children].entries()) {
    button.setAttribute('aria-pressed', i === selectedHour)
    button.classList.toggle('warn', Boolean(result.slots?.[i].risk))
  }
  if (!result.slots) return
  const slot = result.slots[selectedHour]
  decision.append(node('small', '风险 ' + result.hoursAtRisk + ' 小时 · 全部恢复后仍不足 ' +
    result.hoursShort + ' 小时 · 所选时段预计可用 ' + slot.available + ' 个'))
  const detail = slot.gaps.map(g => (g.key === 'requests' ? '请求 ' : 'Token ') + number(g.risk))
  decision.append(node('small', '所选时段含余量缺口 · ' + detail.join(' · ')))
}

function drawChart() {
  const series = plan[metric]
  const peak = Math.max(...series.next)
  selectedHour = series.next.indexOf(peak)
  const totals = node('div')
  totals.className = 'metrics'
  for (const [key, name] of [['requests', '请求'], ['tokens', 'Token']]) {
    const switcher = node('button')
    switcher.append(node('small', '未来 24 小时' + name), node('b', short(plan[key].total)))
    switcher.title = name + ' · ' + number(plan[key].total)
    switcher.setAttribute('aria-pressed', key === metric)
    switcher.onclick = () => {
      metric = key
      drawChart()
    }
    totals.append(switcher)
  }
  const chart = node('div')
  chart.className = 'chart'
  series.next.forEach((value, i) => {
    const column = node('button')
    const bar = node('i')
    bar.style.height = Math.max(2, Math.round(value / (peak || 1) * 54)) + 'px'
    column.title = plan.slots[i].label + ' · ' + number(value) + (metric === 'tokens' ? ' Token' : ' 请求')
    column.setAttribute('aria-label', column.title)
    column.append(bar, node('small', i % 3 === 0 ? plan.slots[i].slot : ''))
    column.onclick = () => {
      selectedHour = i
      showCapacity()
    }
    chart.append(column)
  })
  const reading = node('small')
  reading.id = 'reading'
  const percent = n => n == null ? '暂无' : (n * 100).toFixed(1) + '%'
  const score = node('small', '回测 WAPE ' + percent(series.error) + ' · 同期基线 ' + percent(series.baseline))
  score.title = '绝对误差之和 / 实际总量，越低越好'
  $('#outlook').replaceChildren(totals, chart, reading, score)
  showCapacity()
}

function showForecast() {
  plan = forecast(pool.hours, data.history.current_hour, data.history.timezone)
  if (plan.ready) drawChart()
  else {
    $('#outlook').replaceChildren(node('p', '需至少 28 天历史且近 28 天有 14 个活跃日，最近一周需有请求。'))
    showCapacity()
  }
}

function showPlatform() {
  pool = data.history.platforms.find(item => item.platform === platform.value)
  const all = data.snapshot.rows.filter(row => row.platform === platform.value)
  members = all.filter(row => row.stats)
  $('#coverage').textContent = '覆盖 ' + members.length + '/' + all.length + ' · ' + data.history.timezone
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
