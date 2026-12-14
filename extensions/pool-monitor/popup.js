import { quotaLabel } from './quota.mjs'
import { matchesStatus, permissionFor, siteOrigin } from './pool.mjs'
import { renderAnalytics } from './analytics.mjs'
import { limitKey } from './automation.mjs'

const $ = selector => document.querySelector(selector)
const filters = { ok: '正常可用', paused: '503 不可调度', limited: '限流中', error: '错误账号', off: '不可调度', all: '账号总数' }
const search = $('input[type=search]')
let selected = 'all'
let rows = []

function element(tag, text) {
  const node = document.createElement(tag)
  node.textContent = text
  return node
}

function renderList() {
  const query = search.value.toLowerCase().trim()
  const list = document.createDocumentFragment()
  for (const row of rows) {
    if (!matchesStatus(row, selected)) continue
    if (!(row.name + ' #' + row.id + ' ' + row.platform).toLowerCase().includes(query)) continue
    const li = document.createElement('li')
    li.className = row.kind
    const info = document.createElement('div')
    const name = element('strong', row.name || '未命名')
    name.title = row.name
    info.append(name, element('small', row.platform + ' · #' + row.id))
    if (row.quota) {
      const clock = value => new Date(value).toLocaleString('zh-CN', {
        month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
      })
      const details = document.createElement('details')
      details.className = 'quota'
      const summary = element('summary', quotaLabel(row.quota))
      details.append(summary)
      if (row.quota.observed) details.append(element('small', '采样 ' + clock(row.quota.observed)))
      for (const key of ['5h', '7d']) {
        if (row.quota[key]?.reset) details.append(element('small', key + ' 重置 ' + clock(row.quota[key].reset)))
      }
      if (!row.quota.observed) details.append(element('small', '暂无有效采样时间'))
      li.append(details)
    }
    const label = !row.groups && row.kind === 'ok' ? '待核实' : row.label
    const status = element('span', row.confirmed ? label + ' · 持续' : label)
    if (row.groups?.length > 1) {
      status.append(element('small', row.kind === 'paused' ? '同时为错误账号' : '同时限流中'))
    } else if (row.kind === 'error') {
      status.append(element('small', row.since ?
        '首次记录 ' + new Date(row.since).toLocaleString('zh-CN', {
          month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit'
        }) : '待复核'))
    } else if (row.recovered) {
      status.append(element('small', '状态已恢复'))
    } else if (row.until) {
      const time = new Date(row.until)
      status.append(element('small', '预计 ' + time.toLocaleString('zh-CN', {
        month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit'
      }) + ' 恢复'))
    }
    li.prepend(info, status)
    list.append(li)
  }
  if (!list.childElementCount) list.append(element('p', rows.length ? '无匹配账号' : '授权范围内暂无账号'))
  $('ul').replaceChildren(list)
}

function renderCounts(verified) {
  if (!verified) selected = 'all'
  $('#legacy').hidden = verified
  $('#filters').replaceChildren()
  for (const [kind, label] of Object.entries(filters)) {
    const count = rows.filter(row => matchesStatus(row, kind)).length
    const button = document.createElement('button')
    button.disabled = !verified && kind !== 'all'
    button.className = kind
    button.setAttribute('aria-pressed', selected === kind)
    button.append(element('span', label), element('b', button.disabled ? '—' : count))
    button.onclick = () => {
      selected = kind
      for (const item of $('#filters').children) item.setAttribute('aria-pressed', item === button)
      renderList()
      $('ul').scrollTop = 0
    }
    $('#filters').append(button)
  }
}

async function render() {
  const state = await chrome.storage.session.get()
  const { config, snapshot, error } = state
  const keys = state.history?.platforms?.map(p => limitKey(config.origin, p.platform)) ?? []
  state.limits = await chrome.storage.local.get(keys)
  const confirmed = new Set(state.review?.incidents.filter(item => item.confirmed).map(item => item.id))
  const labels = { daily: '日报', weekly: '周报', monthly: '月报' }
  const items = state.review?.summary.items ?? []
  $('#digest').hidden = !items.length
  $('#digest div').replaceChildren(...items.map(item =>
    element('small', labels[item.key] + ' · ' + item.end + ' 截止 · ' + item.requests.toLocaleString() +
      ' 请求 · ' + item.tokens.toLocaleString() + ' Token')))
  $('#loading').hidden = true
  if (!config || snapshot) renderAnalytics(state)
  $('form').hidden = !!config
  $('main').hidden = !snapshot
  $('nav').hidden = !config
  $('#host').textContent = config ? new URL(config.origin).host : 'GanglAPI'
  $('#error').textContent = error ? error + (snapshot ? '。以下为上次记录。' : '。等待重新同步。') : ''
  if (!snapshot) {
    selected = 'all'
    search.value = ''
    rows = []
    $('ul').replaceChildren()
    return
  }
  $('#key').value = ''
  rows = snapshot.rows
  for (const row of rows) if (confirmed.has(row.id)) row.confirmed = true
  renderCounts(snapshot.verified === true)
  renderList()
}

async function submit(action) {
  $('#error').textContent = ''
  const btn = $('#' + action)
  btn.disabled = true
  if (action === 'connect') btn.textContent = '正在连接…'
  try {
    const message = { action }
    if (action === 'connect') {
      message.remember = $('#remember').checked
      message.origin = siteOrigin($('#site').value)
      message.key = $('#key').value.trim()
      if (!await chrome.permissions.request(permissionFor(message.origin))) {
        throw new Error('未获得站点访问权限')
      }
    }
    const result = await chrome.runtime.sendMessage(message)
    if (action === 'disconnect' && !result.error) $('form').reset()
    await render()
    if (result.error && !$('#error').textContent) $('#error').textContent = result.error
  } catch (err) {
    $('#error').textContent = err.message
  } finally {
    btn.disabled = false
    $('#connect').textContent = '连接号池'
  }
}

$('form').onsubmit = event => {
  event.preventDefault()
  submit('connect')
}
$('#refresh').onclick = () => submit('refresh')
$('#disconnect').onclick = () => submit('disconnect')
const notificationPermission = { permissions: ['notifications'] }
async function syncBell() {
  const enabled = await chrome.permissions.contains(notificationPermission)
  const button = $('#notify')
  button.setAttribute('aria-pressed', enabled)
  button.title = enabled ? '关闭桌面提醒' : '开启桌面提醒'
  button.setAttribute('aria-label', button.title)
}
$('#notify').onclick = async () => {
  if ($('#notify').getAttribute('aria-pressed') === 'true') {
    await chrome.permissions.remove(notificationPermission)
  } else {
    await chrome.permissions.request(notificationPermission)
  }
  await syncBell()
}
syncBell()
search.oninput = renderList
chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'session') render()
})
async function openPopup() {
  const result = await chrome.runtime.sendMessage({ action: 'restore' }).catch(() => ({ error: '连接服务未响应' }))
  await render()
  if (result.error && !$('#error').textContent) $('#error').textContent = result.error
}
openPopup()
