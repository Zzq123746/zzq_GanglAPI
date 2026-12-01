import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FeatureScene from '../FeatureScene.vue'
import { getDashboardSnapshotV2, type UsageDashboardSnapshotV2Response } from '@/api/usage'
import { formatDateLocalInput } from '@/utils/format'

vi.mock('@/api/usage', () => ({ getDashboardSnapshotV2: vi.fn() }))
vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }),
}))
const load = vi.mocked(getDashboardSnapshotV2)
const today = formatDateLocalInput(new Date())
const usage = { input_tokens: 101, output_tokens: 42, cache_read_tokens: 7, cache_creation_tokens: 9,
  requests: 12, total_tokens: 159, cost: 0, actual_cost: 0 }
const snapshot: UsageDashboardSnapshotV2Response = {
  start_date: today, end_date: today, generated_at: today, granularity: 'day',
  models: [{ model: 'personal-model', ...usage }], trend: [{ date: today, ...usage }],
}

beforeEach(() => load.mockReset())

describe('homepage usage panel', () => {
  it('uses a labelled example for guests and switches between token metrics', async () => {
    const wrapper = mount(FeatureScene)
    expect(load).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('experience.usageDemo')
    const before = wrapper.get('.trend strong').text()
    await wrapper.findAll('.metric-picker button')[1].trigger('click')
    expect(wrapper.get('.trend strong').text()).not.toBe(before)
    expect(wrapper.get('[aria-pressed="true"]').text()).toBe('dashboard.output')
    wrapper.unmount()
  })

  it('ignores the previous account response and aggregates cache reads and writes', async () => {
    let resolveFirst!: (value: UsageDashboardSnapshotV2Response) => void
    load.mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve }))
    load.mockResolvedValueOnce(snapshot)
    const wrapper = mount(FeatureScene, { props: { viewerId: 1 } })
    await wrapper.setProps({ viewerId: 2 })
    await flushPromises()
    resolveFirst({ ...snapshot, models: [] })
    await flushPromises()
    expect(wrapper.text()).toContain('personal-model')
    expect(wrapper.get('.ring-label strong').text()).toBe('12')
    expect(wrapper.get('.trend strong').text()).toBe('101')
    await wrapper.findAll('.metric-picker button')[2].trigger('click')
    expect(wrapper.get('.trend strong').text()).toBe('16')
    await wrapper.setProps({ viewerId: undefined })
    expect(wrapper.text()).not.toContain('personal-model')
    wrapper.unmount()
  })

  it('allows retry after failure and shows empty personal usage without sample data', async () => {
    load.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ ...snapshot, models: [], trend: [] })
    const wrapper = mount(FeatureScene, { props: { viewerId: 1 } })
    await flushPromises()
    await wrapper.get('.notice button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('dashboard.noUsageRecords')
    expect(wrapper.findAll('.day')).toHaveLength(7)
    expect(wrapper.get('.trend strong').text()).toBe('0')
    wrapper.unmount()
  })

  it('keeps the top five models and aggregates the remaining requests accurately', async () => {
    const requests = [30, 20, 15, 10, 8, 7, 6, 4]
    load.mockResolvedValueOnce({ ...snapshot, models: requests.map((count, i) => ({
      ...usage, model: `model-${i + 1}`, requests: count,
    })).reverse() })
    const wrapper = mount(FeatureScene, { props: { viewerId: 1 } })
    await flushPromises()
    expect(wrapper.get('.ring-label strong').text()).toBe('100')
    expect(wrapper.findAll('.model-name').map(row => row.text())).toEqual([
      'model-1', 'model-2', 'model-3', 'model-4', 'model-5', 'dashboard.platformOther',
    ])
    expect(wrapper.findAll('.legend-label strong').map(row => row.text())).toEqual(['30%', '20%', '15%', '10%', '8%', '17%'])
    const widths = wrapper.findAll('.legend-track > span').map(row => parseFloat((row.element as HTMLElement).style.width))
    expect(widths).toEqual([30, 20, 15, 10, 8, 17])
    expect(widths.reduce((total, percent) => total + percent, 0)).toBe(100)
    wrapper.unmount()
  })
})
