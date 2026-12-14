import { assessTokens, capacityMembers, quotaCondition, tokenOutlook } from './quota.mjs'
import { forecast, capacity, capacityReference, chartSeries } from './forecast.mjs'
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
let metric = 'tokens'
let selectedHour = 0
let view
let plan
let members
let supply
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
let reference
let balance
const percent = n => n == null ? '暂无' : (n * 100).toFixed(1) + '%'

const sources = { current: '本号换算', history: '本号历史', peer: '同池估算', load: '用量推算', shared: '共享额度', unknown: '待采样' }

function showInventory(report, reserve, label) {
  const { inventory, total } = report
  const accounts = new Map(members.map(row => [row.id, row]))
  const unknown = inventory.filter(a => a.source === 'unknown').length
  const head = node('div')
  head.className = 'inventory'
  const title = unknown ? '已估算部分' : pool.scoped ? '统计范围余量' : '整池余量'
  head.append(node('strong', unknown && !total ? '整池余量待采样' : title + '约 ' + short(total) + ' Token'))
  const bar = node('div')
  bar.className = 'allocation'
  bar.hidden = !total
  head.append(bar)
  for (const [state, name] of [['ready', '现在可用'], ['waiting', '等待恢复'], ['offline', '暂不可用']]) {
    const rows = inventory.filter(a => a.state === state && a.source !== 'shared')
    const amount = rows.reduce((sum, row) => sum + row.left, 0)
    const segment = node('i')
    segment.className = state
    segment.style.width = (total ? amount / total * 100 : 0) + '%'
    bar.append(segment)
    const line = node('div')
    line.className = 'portion ' + state
    const pending = rows.filter(a => a.source === 'unknown').length
    line.append(node('span', name), node('span', rows.length + ' 个号'),
      node('b', pending && pending === rows.length ? '待采样' : short(amount) + (pending ? ' + 未知' : '')))
    head.append(line)
  }
  const breakdown = Object.entries(sources).map(([key, name]) => {
    const count = inventory.filter(a => a.source === key).length
    return count && name + ' ' + count
  }).filter(Boolean)
  head.append(node('small', breakdown.join(' · ')))
  if (inventory.some(a => a.source === 'shared')) head.append(node('small', '共享账号随母账号计算，余量只加一次。'))
  if (report.weak) head.append(node('small', '缺少额度样本，部分账号仅按历史用量推算，误差可能较大。'))
  const detail = node('details')
  detail.id = 'inventory'
  detail.append(node('summary', '查看 ' + inventory.length + ' 个账号的容量明细'))
  const table = node('table')
  const header = table.createTHead().insertRow()
  for (const col of ['账号', '估算依据', '剩余 Token']) header.append(node('th', col))
  const body = table.createTBody()
  for (const a of inventory) {
    const row = body.insertRow()
    const member = accounts.get(a.id)
    const name = row.insertCell()
    name.append(node('strong', member.name), node('small', '#' + a.id))
    name.title = member.name
    const basis = row.insertCell()
    const status = a.state === 'waiting' ?
      (member.expires && member.expires <= a.ready * 1000 ? '恢复前到期' : label(a.ready) + ' 恢复') :
      a.state === 'ready' ? '现在可用' : a.source === 'shared' ? '不重复计入' :
        member.kind === 'ok' ? '暂不可用' : member.label
    basis.append(node('span', sources[a.source]), node('small', status))
    const amount = row.insertCell()
    amount.textContent = a.source === 'unknown' || a.source === 'shared' ? '—' : short(a.left)
    if (a.five && a.week) {
      amount.title = '剩余 ' + number(a.left) + ' Token'
      amount.append(node('small', short(a.five) + ' / ' + short(a.week)))
    }
  }
  detail.append(node('small', '右栏小字为 5 小时 / 7 天的估计总容量。'), table)
  head.append(detail)
  reserve.append(head)
}

function showBalance() {
  balance = null
  const panel = $('#balance')
  const report = pool.tokenReport
  panel.hidden = backtest || !report || !data.snapshot.verified
  if (panel.hidden) return
  const label = seconds => new Date(seconds * 1000).toLocaleString('zh-CN', {
    timeZone: data.history.timezone, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
  })
  const reserve = $('#reserve')
  reserve.replaceChildren()
  const note = text => reserve.append(node('small', text))
  const summary = $('#balance summary strong')
  const outlook = tokenOutlook(report, horizon)
  const high = tokenOutlook(report, horizon, 'high')
  const scenario = { p50: 'typical', p90: 'high' }[$('#quantile').value]
  if (plan.ready && scenario) {
    balance = assessTokens(report, horizon, supply, reference.limits.tokens, scenario)
  }
  const missing = report.eligible - report.known
  if (report.inventory) {
    summary.textContent = !report.known && report.eligible ? '可用余量待采样' :
      (missing ? '已估可用约 ' : '当前可用约 ') + short(report.remaining) + ' Token'
    $('#balance summary span').textContent = (pool.scoped ? '统计范围 ' : '全池 ') + report.inventory.length + ' 个号'
    showInventory(report, reserve, label)
  } else {
    summary.textContent = !report.known ? '整池 Token 余量未知' :
      (missing ? '已知约剩 ' : '整池约剩 ') + short(report.remaining) + ' Token'
    $('#balance summary span').textContent = '覆盖 ' + report.known + '/' + report.eligible
    note('更新 GanglAPI 服务端后可查看全池账号明细。')
  }
  panel.classList.toggle('caution', Boolean(outlook?.first || missing))
  note(label(report.at) + ' 采样 · 近 10 分钟用了 ' + short(report.ten) + ' Token，近 1 小时用了 ' + short(report.hour) + '。')
  if (!report.inventory) note('统计范围 ' + members.length + ' 个号，' + report.eligible + ' 个正常或暂时受限，' + report.waiting + ' 个待恢复，' + missing + ' 个余量未知。')
  if (report.reset) note('最近一次额度重置预计在 ' + label(report.reset) + '。')
  if (report.waiting) {
    if (!report.inventory) note('等待恢复的账号目前另有约 ' + short(report.waitingTokens) + ' 已知 Token，暂不计入可用量。')
    if (report.recoveries.length) {
      const batches = new Map()
      for (const at of report.recoveries) batches.set(label(at), (batches.get(label(at)) ?? 0) + 1)
      for (const [at, n] of batches) note(at + ' 预计恢复 ' + n + ' 个号')
    }
    if (report.uncertain) note(report.uncertain + ' 个号将在恢复前到期，已排除。')
  }
  if (outlook) {
    note('从现在起约 ' + horizon + ' 小时，常规需求约 ' + short(outlook.demand) + ' Token。' +
      (outlook.first ? '预计 ' + label(outlook.first.at) + ' 所在时段开始紧张，已知余量合计差约 ' + short(outlook.gap) + '。' :
        '预计到时已知账号还剩约 ' + short(outlook.remaining) + '。'))
    if (outlook.last) {
      note(!outlook.afterKnown ? '本时段内未覆盖最后一批恢复后的完整计算时段。' :
        outlook.overlaps && !outlook.afterGap ? '恢复所在时段有缺口，之后的完整时段预计够用。' :
        outlook.afterGap ? '最后一批恢复后，已知余量仍差约 ' + short(outlook.afterGap) + ' Token。' : '最后一批恢复后，已知余量预计能覆盖后续需求。')
      note('若恢复推迟 30 分钟，常规需求下已知余量差约 ' + short(outlook.delayedGap) + ' Token。')
    }
    if (high) note('高需求情形下已知余量差约 ' + short(high.gap) + ' Token。')
    if (missing) {
      note('以上余量和缺口仅按有数据的 ' + report.known + ' 个号计算。其余 ' + missing + ' 个号的余量未知。')
      if (plan.ready && reference.limits.tokens && balance?.first && balance.residual == null) {
        note('账号状态与余量采样范围有变化，先按已知余量判断，等待下次同步。')
      } else if (plan.ready && reference.limits.tokens) {
        const source = reference.sources.tokens === 'manual' ? '手动设置' : '历史忙时'
        note('判断能否补足缺口时，按' + source + '每号每小时 ' + short(reference.limits.tokens) +
          ' Token 估算。先看能否逐段补足，再看提前分担用量能否避免缺口。实际还取决于剩余额度。')
      } else note('缺少忙时样本，暂按已知余量提示需要分担的用量。')
    }
  } else {
    note(report.inventory ? '暂缺可调度账号的预测数据，请查看上方明细。' : '需要授权额度读取，并有近期的双窗口使用率、重置时间和对应的用量日志。')
  }
  note('按各账号过去的消耗比例估算，模型、缓存和外部用量变化都会影响结果。')
}

function showTokenVerdict(summary, hourlyRisk, low) {
  const { missing, status, first, recovery, last, afterKnown, afterGap } = balance
  const report = pool.tokenReport
  const basis = reference.sources.tokens === 'manual' ? '按手动设置' : '按历史忙时'
  const amount = report.inventory ? '可用余量' : '已知余量'
  const titles = {
    covered: amount + (hourlyRisk ? '预计够用，留意用量高峰' : '预计够用，暂不建议扩容'),
    supported: basis + '估算，其余账号有望补足',
    temporary: '恢复前可能吃紧，恢复后预计够用',
    watch: last && !afterKnown ? '恢复前可能吃紧，留意限流' : 'Token 可能吃紧，建议关注',
    review: amount + '持续不足，先核实其余账号',
    pressure: (last ? '恢复后仍' : 'Token ') + '可能持续吃紧，' + (low ? '先复核用量' : '建议评估扩容')
  }
  summary.className = hourlyRisk || (first && status !== 'supported') ? 'warning' :
    low || status === 'supported' ? 'pending' : ''
  const note = text => summary.append(node('small', text))
  summary.replaceChildren(node('strong', titles[status] + (low ? ' · 谨慎参考' : '')))
  if (report.inventory) {
    const scope = report.inventory.some(a => a.source === 'unknown') ? '部分账号约剩 ' : pool.scoped ? '统计范围约剩 ' : '全池约剩 '
    note(scope + short(report.total) + ' Token' + (report.estimated ? ' · ' + report.estimated + ' 个号参考历史或同池用量' : ''))
  }
  note('近 10 分钟用 ' + short(report.ten) + ' · 未来 ' + horizon + 'h 需约 ' + short(balance.demand) + ' Token')
  if (first && missing) {
    note('其余 ' + missing + ' 个号需合计分担约 ' + short(balance.gap) + ' Token')
    if (balance.residual) note(basis + '乐观估算，仍差约 ' + short(balance.residual) + ' Token')
  }
  const minutes = recovery && Math.ceil((recovery - report.at) / 60)
  const wait = recovery ? '首批约 ' + minutes + ' 分钟后恢复' : ''
  const gap = first ? new Date(first.at * 1000).toLocaleTimeString('zh-CN', {
    timeZone: data.history.timezone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
  }) + ' 起已知量可能不足' : ''
  if (wait && (!first || first.at >= recovery) && recovery < report.at + horizon * 3600) {
    note('预计能撑到首批恢复（约 ' + minutes + ' 分钟后）')
    if (gap) note(gap)
  } else if (gap || wait) note([gap, wait].filter(Boolean).join(' · '))
  if (missing && first && last && afterKnown && afterGap && status === 'review') {
    note('全部恢复后仍需分担约 ' + short(afterGap) + ' Token')
  }
}

function showCapacity() {
  const verified = data.snapshot.verified
  const quantile = $('#quantile').value
  const risk = verified ? capacity(plan, supply, reference.limits, horizon, quantile) : null
  const summary = $('#verdict')
  const decision = $('#decision')
  decision.replaceChildren()
  const manual = Object.values(reference.sources).filter(v => v === 'manual').length
  const partial = risk?.metrics.length < 2
  const source = manual === 2 ? '手动设置' : manual ? '含手动设置' : '自动估算'
  $('#capacity summary span').textContent = !risk ? '请更新服务端' :
    risk.metrics.length ? source + (partial ? ' · 仅' + (risk.metrics[0] === 'requests' ? '请求' : 'Token') : '') : '正在积累样本'
  for (const [i, button] of [...$('.chart').children].entries()) {
    button.classList.toggle('warn', Boolean(risk?.slots[i].risk))
  }
  if (!verified) {
    summary.className = 'pending'
    summary.replaceChildren(node('strong', '请更新服务端，核实账号可用数'))
    return
  }
  const { first, hoursAtRisk, hoursShort, metrics, slots } = risk
  const slot = slots[selectedHour]
  const when = slot.label.split(' GMT')[0]
  const low = plan.confidence === 'low'
  const candidates = members.filter(row => row.kind === 'ok' || row.kind === 'limited')
  const quota = quotaCondition(candidates)
  const hasQuota = members.some(row => row.quota)
  const incomplete = pool.platform === 'openai' && quota.full < candidates.length
  const cautious = low || partial || incomplete || quota.low > 0
  const worst = slots.reduce((a, b) => b.required - b.available > a.required - a.available ? b : a)
  const context = horizon + ' 小时内'
  let title
  let reason
  if (first) {
    title = context + '有 ' + hoursAtRisk + ' 小时可能不够用'
    reason = first.label.split(' GMT')[0] + ' 起' + (first.noSupply ? '无可用号' : '有压力')
    if (slots.some(s => s.potential > s.available)) {
      reason += hoursShort ? '，解限后仍有 ' + hoursShort + ' 小时紧张' : '，解限后有望缓解'
    } else if (first.required && first.risk) {
      reason += '，需约 ' + first.required + ' 个，预计可用 ' + first.available + ' 个'
    }
  } else if (!metrics.length) {
    title = '还在积累用量，暂不能判断是否够用'
    reason = '已记录 ' + reference.samples.requests.hours + ' 个活跃小时，需至少 24 小时并覆盖 3 天'
  } else {
    title = context + (cautious ? '用量在参考范围内' : '预计够用')
    reason = '最紧张时约需 ' + worst.required + ' 个号，预计可用 ' + worst.available + ' 个'
  }
  const caveat = !metrics.length ? '' : low ? ' · 谨慎参考' : partial ? ' · 仅一项指标' : ''
  summary.className = first || quota.low ? 'warning' : cautious ? 'pending' : ''
  summary.replaceChildren(node('strong', title + caveat), node('small', reason))

  if (hasQuota || incomplete) {
    const line = !hasQuota ? '额度未授权，仅按历史用量估算' :
      '双窗口额度已核实 ' + quota.full + '/' + candidates.length + ' · 低余额 ' + quota.low + ' · 已用完 ' + quota.blocked
    summary.append(node('small', line))
  }
  if (balance) showTokenVerdict(summary, first, low || pool.tokenReport.weak)
  const timing = slot.recovered ? '，含预计恢复的 ' + slot.recovered + ' 个号' : ''
  decision.append(node('strong', when + ' 预计可用 ' + slot.available + ' 个号' + timing))
  if (slot.available) {
    const avg = key => short(Math.round(plan[key][quantile][selectedHour] / slot.available))
    decision.append(node('small', '均摊后每号需处理约 ' + avg('requests') + ' 次请求、' + avg('tokens') + ' Token。'))
  }
  if (slot.required != null && !(slot.noSupply && slot.required === 0)) {
    decision.append(node('small', '按所选用量约需 ' + number(slot.required) + ' 个号' +
      (slot.risk ? '，预计少 ' + number(slot.required - slot.available) + ' 个。' : '，预计能覆盖。')))
  }
  if (slot.potential > slot.available) {
    decision.append(node('small', '若临时限制解除，可用 ' + slot.potential + ' 个号。' +
      (slot.short && slot.required ? '仍差约 ' + number(slot.required - slot.potential) + ' 个。' : '')))
  }
  if (hasQuota) {
    decision.append(node('small', '正常及临时受限账号中，' + quota.known + ' 个有近期额度记录。任一窗口剩余不超过 10% 时提示低余额，耗尽则等重置。'))
  } else if (incomplete) {
    decision.append(node('small', '在受限密钥中勾选「读取及主动刷新授权账户额度与快照」后刷新插件，即可查看已采样的余额。'))
  }
  for (const key of ['requests', 'tokens']) {
    const name = key === 'requests' ? '次请求' : 'Token'
    const sample = reference.samples[key]
    const value = reference.limits[key]
    const basis = reference.sources[key] === 'manual' ? '手动设置' : '取 ' + sample.busy + ' 个忙时的中位数'
    decision.append(node('small', value ? '每号每小时参考 ' + number(value) + ' ' + name + '，' + basis + '。' :
      (key === 'requests' ? '请求' : 'Token') + ' 样本不足，已记录 ' + sample.hours + ' 小时，覆盖 ' + sample.days + ' 天。'))
  }
  decision.append(node('small', '按近 28 天忙时的实际用量估算，真实上限可能不同。503 暂停和错误账号需确认恢复后才计入。'))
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
  $('#horizon').hidden = $('#quantile').hidden = $('#capacity').hidden = $('#verdict').hidden = backtest
  $('#replay').hidden = !backtest
  const totals = node('div')
  totals.className = 'metrics'
  for (const [key, name] of [['requests', '请求'], ['tokens', 'Token']]) {
    const group = backtest ? plan[key].recent.p50 : plan[key][quantile].slice(0, horizon)
    const total = group.reduce((a, b) => a + b, 0)
    const switcher = node('button')
    switcher.append(node('small', (backtest ? '24 小时预测' : '下个整点起 ' + horizon + 'h ') + name + '量'), node('b', short(total)))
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
  showBalance()
  selectHour(plotted.focus)
}

function showForecast() {
  plan = forecast(pool.forecast, data.history.current_hour, data.history.timezone)
  $('#signal').textContent = pool.anomaly === 'spike' ? '上小时请求突增' :
    pool.anomaly === 'drop' ? '上小时请求骤降' : ''
  $('#selectors').hidden = $('#quality').hidden = $('#capacity').hidden = $('#verdict').hidden = !plan.ready
  if (!plan.ready) {
    backtest = false
    showBalance()
    $('#outlook').replaceChildren(node('p', plan.status))
    return
  }
  reference = capacityReference(pool.hours, data.history.current_hour, data.history.timezone, limits)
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
  supply = capacityMembers(members, pool.tokenReport)
  pool.scoped = members.length !== all.length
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
  $('#interval').textContent = health ? '每 5 分钟刷新' : '每 10 分钟分析'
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
    reference = capacityReference(pool.hours, data.history.current_hour, data.history.timezone, limits)
    showBalance()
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
