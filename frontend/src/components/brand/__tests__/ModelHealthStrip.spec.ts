import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ModelHealthStrip from '../ModelHealthStrip.vue'
import type { HomeModelMonitoring } from '@/utils/homeModelMonitoring'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh-CN' } }) }))
function sample(rate: number | null): HomeModelMonitoring {
  return { latency: 5890, throughput: null, successRate: rate, kind: 'probes', updatedAt: '2026-12-03T01:43:00+08:00',
    points: [{ time: '2026-12-03T01:43:00+08:00', state: 'healthy' }] }
}
describe('single-line model monitoring', () => {
  it('shows independent output speed and keeps latency, availability and the hidden date', () => {
    const wrapper = mount(ModelHealthStrip, { props: { data: { ...sample(98), speedTestEnabled: true, outputSpeed: 40.25 }, emptyKey: 'empty' } })
    expect(wrapper.get('.model-output-speed').text()).toContain('40.3 tok/s')
    expect(wrapper.get('.model-output-speed').attributes('title')).toBe('homeModels.outputSpeedHint')
    expect(wrapper.get('.model-metrics').text()).toContain('5.89 s')
    expect(wrapper.get('.model-health-rate').text()).toBe('98.0%')
    expect(wrapper.find('time').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows an unavailable speed instead of inventing a rate', () => {
    const wrapper = mount(ModelHealthStrip, { props: { data: { ...sample(100), speedTestEnabled: true, outputSpeed: null }, emptyKey: 'empty' } })
    expect(wrapper.get('.model-output-speed').text()).toContain('—')
    expect(wrapper.get('.model-output-speed').text()).not.toContain('tok/s')
    wrapper.unmount()
  })
  it.each([
    [100, 'healthy', '100.0%'], [95, 'healthy', '95.0%'], [94.99, 'healthy', '94.9%'],
    [90, 'healthy', '90.0%'], [89.99, 'warning', '89.9%'],
    [80, 'warning', '80.0%'], [79.5, 'critical', '79.5%'], [0, 'critical', '0.0%'],
    [null, 'unknown', '—'], [NaN, 'unknown', '—'], [101, 'unknown', '—'],
  ])('colors %s consistently with the agreed thresholds', (rate, state, label) => {
    const wrapper = mount(ModelHealthStrip, { props: { data: sample(rate as number | null), emptyKey: 'empty' } })
    expect(wrapper.get('.model-health-rate').classes()).toContain(`rate-${state}`)
    expect(wrapper.get('.model-health-rate').text()).toBe(label)
    wrapper.unmount()
  })
  it('keeps latency and status bars without a visible timestamp and updates colors with new data', async () => {
    const wrapper = mount(ModelHealthStrip, { props: { data: sample(100), emptyKey: 'empty' } })
    expect(wrapper.find('time').exists()).toBe(false)
    expect(wrapper.get('.model-metrics').text()).toContain('5.89 s')
    expect(wrapper.get('.model-health-rate').element.nextElementSibling).toBe(wrapper.get('.model-health-bars').element)
    expect(wrapper.get('.model-health-history').element.nextElementSibling).toBe(wrapper.get('.model-metrics').element)
    expect(wrapper.find('.model-health-window').exists()).toBe(false)
    expect(wrapper.get('.model-health-rate').attributes('title')).toContain('homeModels.availability7d')
    await wrapper.setProps({ data: sample(79.5) })
    expect(wrapper.get('.model-health-rate').classes()).toContain('rate-critical')
    wrapper.unmount()
  })
})
