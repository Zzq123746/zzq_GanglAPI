import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import type { QualityResult } from '@/api/quality'
import QualityGradeChecks from '../QualityGradeChecks.vue'
import QualityView from '../QualityView.vue'

const { get, request } = vi.hoisted(() => ({ get: vi.fn(), request: vi.fn() }))
vi.mock('@/api/client', () => ({ default: { get, request } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

it('explains the road cap and lets the admin check the wheel position in the original frames', async () => {
  const result = {
    Score: 89, ScoreLimit: 89, Parts: [15, 15, 15, 20, 10, 10, 10, 5],
    Checks: [{
      Name: '画面美观及细节', Score: 10, Max: 10, Frames: [2, 8], Finding: '画面清晰',
      Road: [
        { Frame: 2, State: 'off_center', Finding: '两轮都贴着路沿' },
        { Frame: 8, State: 'unclear', Finding: '路边有遮挡' },
        { Frame: 16, State: 'off_center', Finding: '两轮骑上草地' }
      ]
    }],
    SampleMS: Array.from({ length: 18 }, (_, n) => n * 300 + 27)
  } as QualityResult
  const wrapper = mount(QualityGradeChecks, { props: { result, playable: true } })
  expect(wrapper.text()).toContain('偏离道路中部，未达到优秀标准')
  expect(wrapper.text()).toContain('分项合计 100 分，最高计 89 分，最终 89 分')
  expect(wrapper.text()).toContain('两轮骑上草地')
  expect(wrapper.text()).not.toContain('关键项目失效')
  await wrapper.get('button[aria-label="骑行位置检查 · 查看第 16 帧"]').trigger('click')
  expect(wrapper.emitted('seek')).toEqual([[4527]])
  const check = result.Checks![0]
  await wrapper.setProps({
    playable: false,
    result: { ...result, Score: 100, ScoreLimit: 0, Checks: [{
      ...check, Road: check.Road!.map(({ Frame }) => ({ Frame, State: 'no_road', Finding: '纯色背景' }))
    }] }
  })
  expect(wrapper.text()).toContain('画面没有道路，骑行位置不影响评分')
  expect(wrapper.text()).not.toContain('89 分')
  expect(wrapper.find('button').exists()).toBe(false)
  wrapper.unmount()
})

it('shows the chain evidence and seeks to the numbered sample, not its position in the close-ups', async () => {
  const result = {
    Score: 79, ScoreLimit: 79, Parts: [15, 8, 15, 20, 10, 10, 10, 5],
    Checks: [{
      Name: '自行车结构', Score: 8, Max: 15, Frames: [1, 4], Finding: '车架完好',
      Chain: [
        { Frame: 1, State: 'missing', Finding: '后轴与牙盘之间为空' },
        { Frame: 6, State: 'unclear', Finding: '脚部遮挡' },
        { Frame: 12, State: 'broken', Finding: '链条未接到飞轮' },
        { Frame: 17, State: 'connected', Finding: '可见两段传动线' }
      ]
    }],
    SampleMS: Array.from({ length: 18 }, (_, n) => n * 300 + 27)
  } as QualityResult
  const wrapper = mount(QualityGradeChecks, { props: { result, playable: true } })
  expect(wrapper.text()).toContain('多帧显示链条缺失或断开')
  expect(wrapper.text()).toContain('分项合计 93 分，最高计 79 分，最终 79 分')
  expect(wrapper.text()).toContain('看不清')
  expect(wrapper.text()).toContain('链条未接到飞轮')
  await wrapper.get('button[aria-label="链条检查 · 查看第 12 帧"]').trigger('click')
  expect(wrapper.emitted('seek')).toEqual([[3327]])
  await wrapper.setProps({ playable: false })
  expect(wrapper.find('button').exists()).toBe(false)
  expect(wrapper.text()).toContain('第 12 帧')
  wrapper.unmount()
})

it('skips a mismatched model, preserves the earlier score in history and marks only full runs for publication', async () => {
  const model = 'gpt-6.2-sol'
  const old = {
    ID: 42, Batch: '123456789012', Account: 69, Model: model, Kind: 'pelican',
    Verdict: 'graded', Score: 67, HasWork: true, Video: true, Created: '2026-12-29T19:40:00Z'
  }
  const fp = {
    Account: 69, Model: model, Kind: 'fingerprint', Verdict: 'mismatch', Blocked: true,
    Good: 0, Created: '2026-12-29T19:42:00Z'
  }
  get.mockResolvedValue({
    data: {
      GalleryEnabled: true,
      Config: { Mode: 'auto', Confidence: 60, Models: [{ Model: model }], Rules: [], Recover: 2, Pelican: 180, Fingerprint: 180 },
      Accounts: [69, 188].map((ID) => ({ ID, Name: String(ID), Available: true })),
      States: [old, fp, {
        ...fp, Account: 188, Verdict: 'match', Blocked: false, Valid: 3, GradeUntil: '2099-01-01T00:00:00Z'
      }],
      Cycle: { Origin: 'scheduled', Batch: old.Batch, Planned: 11, Completed: 6, Graded: 4, Skipped: 1 },
      History: [
        { ...old, Selection: 'pending' },
        { ...old, ID: 41, Selection: 'other' },
        { ...old, ID: 40, Published: true, Selection: 'winner' }
      ],
      Trend: [], Groups: {}, Bytes: 0
    }
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  const wrapper = mount(QualityView, { global: { stubs: { QualityVideo: true } } })
  try {
    await flushPromises()
    expect(wrapper.text()).toContain('已处理 6 / 11')
    const [blocked, healthy] = wrapper.findAll('tbody tr')
    expect(blocked.text()).toContain('已跳过')
    expect(blocked.text()).toContain('等待指纹恢复')
    expect(blocked.text()).not.toContain('67 分')
    expect(healthy.text()).not.toContain('已跳过')
    const kind = wrapper.findAll('select').find((el) => el.text().includes('仅鹈鹕'))!
    await kind.setValue('pelican')
    expect(blocked.get('.actions button').attributes('disabled')).toBeDefined()
    expect(healthy.get('.actions button').attributes('disabled')).toBeUndefined()
    await kind.setValue('')
    const run = async (label: string, accounts: number[], all: boolean) => {
      await wrapper.findAll('button').find((button) => button.text().startsWith(label))!.trigger('click')
      await flushPromises()
      expect(request.mock.lastCall?.[0].data).toMatchObject({ Action: 'run', Accounts: accounts, All: all })
    }
    await run('检测全部', [69, 188], true)
    await run('立即检测', [69], false)
    await healthy.get('input[type=checkbox]').setValue(true)
    await run('检测所选', [188], false)
    await wrapper.findAll('nav button').find((el) => el.text() === '鹈鹕作品')!.trigger('click')
    await flushPromises()
    const [pending, other, winner] = wrapper.findAll('article')
    expect(pending.text()).toContain('67')
    expect(pending.text()).toContain('整轮未结束')
    expect(pending.text()).toContain('批次 12345678')
    expect(other.text()).toContain('未入选')
    for (const card of [pending, other]) {
      expect(card.findAll('button').some((el) => el.text() === '展示')).toBe(false)
    }
    expect(winner.text()).toContain('本轮最高分 · 已发布')
    expect(winner.text()).toContain('隐藏')
  } finally {
    wrapper.unmount()
    confirm.mockRestore()
  }
})

it.each([true, false])('shows the grading attempts without inventing a score (graded=%s)', async (graded) => {
  const model = 'gpt-6.2-sol'
  const result = {
    ID: 15, Account: 112, Model: model, Kind: 'pelican', Batch: 'bb6e1610', HasWork: true,
    Judge: 127, JudgeModel: model, GradeRetry: '初评 #69 · gpt-6.2-sol，缺少有效的关键帧证据 Evidence',
    Verdict: graded ? 'graded' : 'error',
    Score: graded ? 85 : 0,
    Parts: graded ? [13, 14, 13, 16, 9, 8, 8, 4] : null,
    References: [{ ID: 19, Title: '自定义模板', Grade: 'excellent' }],
    Reason: graded ? '姿势自然' : '重评未计分，评分明细 Parts 必须包含 8 项分数',
    Created: '2026-12-29T15:50:00Z'
  }
  get.mockResolvedValue({
    data: {
      GalleryEnabled: false,
      Config: { Mode: 'auto', Confidence: 60, Models: [{ Model: model }], Rules: [], Limit: 1000, Pelican: 180, Fingerprint: 180 },
      Accounts: [{ ID: 112, Name: 'test', Available: true }],
      States: [result, { Account: 112, Model: model, Kind: 'fingerprint', Verdict: 'match', GradeUntil: '2099-01-01T00:00:00Z' }],
      History: [result], Trend: [], Groups: {}, Bytes: 0
    }
  })
  const wrapper = mount(QualityView)
  try {
    await flushPromises()
    for (const tab of ['账号检测', '检测记录', '鹈鹕作品']) {
      const button = wrapper.findAll('nav button').find((item) => item.text() === tab)!
      await button.trigger('click')
      await flushPromises()
      const text = wrapper.get(tab === '鹈鹕作品' ? 'article' : 'tbody tr').text()
      expect(text).toContain('初评 #69')
      expect(text).toContain('缺少有效的关键帧证据')
      expect(text).toContain('#127')
      expect(text).toContain(graded ? '良好' : '评分未完成')
      if (graded) {
        expect(text).toContain('85')
        if (tab === '鹈鹕作品') {
          expect(text).toContain('双脚与踏板联动')
          expect(text).toContain('16 / 20')
          expect(text).toContain('#19 自定义模板')
        }
      } else {
        expect(text).toContain('重评未计分')
        expect(text).not.toContain('0 分 ·')
        if (tab === '账号检测') expect(wrapper.get('tbody tr td:nth-child(3)').text()).toBe('正常')
      }
    }
  } finally {
    wrapper.unmount()
  }
})

it('keeps the recorded threshold and candidate separate from the current threshold and a passing grade', async () => {
  const result = {
    ID: 18, Account: 188, Model: 'gpt-6.2-sol', Kind: 'fingerprint', Batch: '57f9a729',
    Expected: 'gpt-6.2-sol', Prediction: 'gpt-6.3-astra', Comparison: 'upgrade', Threshold: 90,
    Confidence: 69.1, Valid: 3, Verdict: 'uncertain', Reason: '置信度低于门槛，维持原调度',
    Created: '2026-12-29T18:01:00Z'
  }
  get.mockResolvedValue({
    data: {
      GalleryEnabled: false,
      Config: { Mode: 'auto', Confidence: 60, Models: [{ Model: result.Model }], Rules: [], Limit: 1000, Pelican: 180, Fingerprint: 180 },
      Accounts: [{ ID: 188, Name: 'test', Available: true }],
      States: [{ ...result, Threshold: 60, Verdict: 'match', Upgraded: true, Reason: '按新规则匹配' }],
      History: [result, { ...result, ID: 17, Comparison: undefined, Threshold: undefined },
        { ...result, ID: 16, Prediction: '', Comparison: undefined, Confidence: 0, Valid: 2, Reason: '有效样本不足 3 份，维持原调度' }],
      Trend: [], Groups: {}, Bytes: 0
    }
  })
  const wrapper = mount(QualityView)
  try {
    await flushPromises()
    expect(wrapper.text()).toContain('当前指纹门槛 60%')
    expect(wrapper.text()).toContain('向上兼容')
    await wrapper.findAll('nav button').find((item) => item.text() === '检测记录')!.trigger('click')
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('最像 gpt-6.3-astra')
    expect(rows[0].text()).toContain('按排序可向上兼容')
    expect(rows[0].text()).toContain('置信度 69.1% · 3/3 · 门槛 90%')
    expect(rows[0].text()).toContain('维持原调度')
    expect(rows[1].text()).toContain('当时门槛未记录')
    expect(rows[1].text()).not.toContain('向上兼容')
    expect(rows[2].text()).toContain('有效样本不足')
    expect(rows[2].text()).not.toContain('0.0%')
  } finally {
    wrapper.unmount()
  }
})

it('distinguishes a breaker from a hold and shows the actual probe timeline', async () => {
  const fp = {
    Account: 99, Model: 'gpt-6.3-astra', Kind: 'fingerprint', Verdict: 'mismatch', Valid: 3,
    Prediction: 'gpt-5.6-luna', Confidence: 100, Threshold: 60, Reason: '批量保护，未停调。指纹不匹配',
    Batch: 'x', Planned: '2026-12-30T14:51:00Z', Started: '2026-12-30T14:53:00Z',
    Created: '2026-12-30T14:54:00Z', Next: '2026-12-30T15:04:00Z', Delay: '模型限流中'
  }
  get.mockResolvedValue({ data: {
    Config: { Mode: 'auto', Models: [{ Model: fp.Model }], Rules: [], Pelican: 180, Fingerprint: 180 },
    Accounts: [{ ID: 99, Name: 'test', Available: true }], States: [fp],
    History: [fp], Trend: [], Groups: {}, Bytes: 0
  } })
  const wrapper = mount(QualityView)
  try {
    await flushPromises()
    const row = wrapper.get('tbody tr')
    expect(row.text()).toContain('触发批量保护，未新增停调')
    expect(row.text()).toContain('指纹复检')
    expect(row.text()).toContain('模型限流中')
    expect(row.text()).not.toContain('已停调')
    await wrapper.findAll('nav button').find((el) => el.text() === '检测记录')!.trigger('click')
    await flushPromises()
    const history = wrapper.get('tbody tr').text()
    expect(history).toContain('计划')
    expect(history).toContain('开始')
  } finally {
    wrapper.unmount()
  }
})

it('exposes frame evidence in history and seeks only the selected work in the gallery', async () => {
  const work = {
    ID: 66, Batch: 'detail', Account: 188, Judge: 69, Model: 'gpt-6.2-sol', Kind: 'pelican',
    Verdict: 'graded', Score: 39, ScoreLimit: 39, Static: true, HasWork: true, Video: true,
    Created: '2026-12-31T01:00:00Z', Parts: [15, 15, 15, 0, 0, 0, 10, 0],
    Checks: [{ Name: '双脚与踏板联动', Score: 0, Max: 20, Frames: [1, 18], Finding: '踏板始终未动', Critical: true }],
    SampleMS: Array.from({ length: 18 }, (_, n) => n === 17 ? 5972 : n * 300 + 27)
  }
  get.mockResolvedValue({ data: {
    Config: { Mode: 'auto', Models: [{ Model: work.Model }], Rules: [], Pelican: 180, Fingerprint: 180 },
    Accounts: [], States: [], History: [work, { ...work, ID: 65, Checks: undefined, SampleMS: undefined }],
    Trend: [], Groups: {}, Bytes: 0
  } })
  const reviewFrame = vi.fn()
  const wrapper = mount(QualityView, { global: { stubs: {
    QualityVideo: { template: '<div />', methods: { reviewFrame } }
  } } })
  try {
    await flushPromises()
    await wrapper.findAll('nav button').find((item) => item.text() === '检测记录')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('踏板始终未动')
    expect(wrapper.text()).toContain('第 1、18 帧')
    expect(wrapper.find('button[aria-label*="查看第"]').exists()).toBe(false)
    await wrapper.findAll('nav button').find((item) => item.text() === '鹈鹕作品')!.trigger('click')
    await flushPromises()
    const [current, legacy] = wrapper.findAll('article')
    expect(current.text()).toContain('分项合计 55 分，最高计 39 分，最终 39 分')
    expect(legacy.text()).not.toContain('采样帧')
    expect(legacy.get('details').text()).toContain('15 /')
    await current.get('button[aria-label*="查看第 18 帧"]').trigger('click')
    expect(reviewFrame).toHaveBeenCalledTimes(1)
    expect(reviewFrame).toHaveBeenCalledWith(5972)
  } finally {
    wrapper.unmount()
  }
})
