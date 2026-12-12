import { test } from 'node:test'
import assert from 'node:assert/strict'
import { buildReports, hourlyReport, reportCSV } from './pool-monitor/reports.mjs'

const history = {
  start: '2023-12-29', today: '2024-03-01', timezone: 'Asia/Shanghai',
  days: [
    { date: '2024-02-29', requests: 8, tokens: 400 },
    { date: '2024-02-01', requests: 2, tokens: 50 },
    { date: '2024-01-07', requests: 10, tokens: 200 }
  ]
}

test('server dates form full calendar months and mark partial edge periods', () => {
  const { daily, monthly } = buildReports(history)
  assert.equal(daily.length, 64)
  assert.equal(daily[0].start, history.today)
  assert.equal(daily[0].partial, true)
  assert.equal(daily[1].complete, true)
  assert.equal(daily[2].requests, 0)
  assert.deepEqual(monthly.map(p => p.complete), [false, true, true, false])
  assert.deepEqual(monthly.map(p => p.days.length), [1, 29, 31, 3])
  const february = monthly[1]
  assert.equal(february.requests, 10)
  assert.equal(february.tokens, 450)
  assert.equal(february.peakDate, '2024-02-29')
  assert.equal(february.peakRequests, 8)
})

test('weeks start on Monday; the current Sunday still counts as partial', () => {
  const { weekly } = buildReports({ ...history, today: '2024-01-14', days: [history.days[2]] })
  assert.deepEqual(weekly.map(p => [p.start, p.end, p.partial, p.requests]), [
    ['2024-01-08', '2024-01-14', true, 0],
    ['2024-01-01', '2024-01-07', false, 10],
    ['2023-12-29', '2023-12-31', true, 0]
  ])
})

test('CSV includes a BOM, dated rows, and totals without accepting arbitrary cell data', () => {
  const { daily } = buildReports(history)
  assert.equal(reportCSV(daily[1]), '\uFEFF日期,请求数,Token 数\r\n2024-02-29,8,400\r\n合计,8,400\r\n')
  assert.match(reportCSV(daily[0]), /部分周期/)
  assert.throws(() => reportCSV({ ...daily[1], tokens: '=1+1' }))
  assert.throws(() => reportCSV({ ...daily[1], days: [{ ...history.days[0], date: '=1+1' }] }))
})

test('invalid, duplicate, out-of-range and unsafe history is not counted', () => {
  const day = history.days[0]
  for (const days of [
    [day, day], [{ ...day, date: '2024-02-30' }], [{ ...day, date: '2024-03-02' }],
    [{ ...day, requests: -1 }], [{ ...day, tokens: Number.MAX_SAFE_INTEGER }, history.days[1]]
  ]) assert.throws(() => buildReports({ ...history, days }))
  assert.throws(() => buildReports({ ...history, start: '2010-01-01' }))
})

const epoch = value => Date.parse(value) / 1000

test('hourly reports distinguish fall-back slots, skip spring-forward gaps, and preserve totals', () => {
  const zone = 'America/New_York'
  const current = epoch('2024-11-04T05:00:00Z')
  const start = '2024-11-03'
  const hours = [
    { at: epoch('2024-11-03T05:00:00Z'), requests: 3, tokens: 5 },
    { at: epoch('2024-11-03T06:00:00Z'), requests: 7, tokens: 9 }
  ]
  const fall = buildReports({ start, today: '2024-11-04', days: [{ date: start, requests: 10, tokens: 14 }] })
  const report = hourlyReport(fall.daily[1], hours, current, zone)
  assert.equal(report.days.length, 25)
  assert.equal(report.days[1].date, '2024-11-03 01:00 -04:00')
  assert.equal(report.peakDate, '2024-11-03 01:00 -05:00')
  assert.equal(report.peakRequests, 7)
  assert.equal(report.days[3].tokens, 0)
  assert.equal(report.partial, false)
  assert.equal(hourlyReport(fall.daily[1], [], current, zone), fall.daily[1])
  const spring = buildReports({ start: '2024-03-10', today: '2024-03-11', days: [] })
  const prior = hourlyReport(spring.daily[1], [], epoch('2024-03-11T04:00:00Z'), zone)
  assert.equal(prior.days.length, 23)
  assert.equal(prior.days[2].date, '2024-03-10 03:00 -04:00')
})

test('ongoing hourly reports stop at the current server hour and mark it in CSV', () => {
  const today = '2024-04-01'
  const current = epoch('2024-04-01T01:30:00Z')
  const { daily } = buildReports({ start: today, today, days: [] })
  const report = hourlyReport(daily[0], [], current, 'Asia/Kolkata')
  assert.equal(report.days.length, 8)
  assert.equal(report.days[6].partial, false)
  assert.equal(report.days[7].partial, true)
  assert.match(reportCSV(report), /07:00 \+05:30（进行中）/)
  assert.throws(() => reportCSV({ ...report, days: [{ date: '=1+1', requests: 0, tokens: 0 }] }))
  const entry = { at: current, requests: 0, tokens: 0 }
  assert.throws(() => hourlyReport(daily[0], [entry, entry], current, 'UTC'))
  assert.throws(() => hourlyReport(daily[0], [entry], current - 1, 'UTC'))
})
