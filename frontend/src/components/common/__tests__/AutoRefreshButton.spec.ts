import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AutoRefreshButton from '../AutoRefreshButton.vue'
import zh from '@/i18n/locales/zh/common'

describe('auto refresh duration menu', () => {
  it('displays 5 and 10 minutes while emitting intervals in seconds', async () => {
    const wrapper = mount(AutoRefreshButton, { props: { enabled: true, intervalSeconds: 600, countdown: 600, intervals: [30, 60, 120, 300, 600] }, global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } })
    await wrapper.get('button').trigger('click')
    const durations = wrapper.findAll('button[aria-pressed]')
    expect(durations.map(button => button.text())).toEqual(['30 秒', '60 秒', '120 秒', '5 分钟', '10 分钟'])
    expect(durations[4].attributes('aria-pressed')).toBe('true')
    await durations[3].trigger('click')
    await durations[4].trigger('click')
    expect(wrapper.emitted('update:interval')).toEqual([[300], [600]])
    wrapper.unmount()
  })
})
