import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import QualityView from '../QualityView.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ default: { get } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

it.each([true, false])('shows the grading attempts without inventing a score (graded=%s)', async (graded) => {
  const model = 'gpt-6.2-sol'
  const result = {
    ID: 15, Account: 112, Model: model, Kind: 'pelican', Batch: 'bb6e1610', HasWork: true,
    Judge: 127, JudgeModel: model, GradeRetry: '初评 #69 · gpt-6.2-sol，缺少有效的关键帧证据 Evidence',
    Verdict: graded ? 'graded' : 'error',
    Score: graded ? 85 : 0,
    Parts: graded ? [9, 14, 13, 12, 16, 9, 8, 4] : null,
    Reason: graded ? '姿势自然' : '重评未计分，评分明细 Parts 必须包含 8 项分数',
    Created: '2026-12-29T15:50:00Z'
  }
  get.mockResolvedValue({
    data: {
      GalleryEnabled: false,
      Config: { Mode: 'auto', Confidence: 60, Models: [{ Model: model }], Rules: [], Limit: 1000, Pelican: 180, Fingerprint: 180 },
      Accounts: [{ ID: 112, Name: 'test', Available: true }], States: [result],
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
      } else {
        expect(text).toContain('重评未计分')
        expect(text).not.toContain('0 分 ·')
        if (tab === '账号检测') expect(wrapper.get('tbody tr td:nth-child(3)').text()).toBe('待复核')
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
