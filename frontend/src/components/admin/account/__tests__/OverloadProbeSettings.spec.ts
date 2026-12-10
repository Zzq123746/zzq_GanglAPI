import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount, enableAutoUnmount, flushPromises } from '@vue/test-utils'
import OverloadProbeSettings from '../OverloadProbeSettings.vue'

const { getProbeSettings, saveProbeSettings } = vi.hoisted(() => ({
  getProbeSettings: vi.fn(), saveProbeSettings: vi.fn(),
}))
vi.mock('@/api/admin/scheduledTests', () => ({ getProbeSettings, saveProbeSettings }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { vi.resetAllMocks() })

function open() {
  return mount(OverloadProbeSettings, {
    global: { stubs: { BaseDialog: { template: '<section><slot /></section>' } } },
  })
}

it('loads the stored settings and saves an edited schedule with the switch', async () => {
  getProbeSettings.mockResolvedValue({ enabled: false, recovery_cron: '*/30 * * * *', recovery_successes: 5 })
  saveProbeSettings.mockResolvedValue(undefined)
  const wrapper = open()
  await flushPromises()
  await wrapper.get('[role=switch]').trigger('click')
  await wrapper.get('input').setValue('*/15 * * * *')
  await wrapper.get('input[type=number]').setValue('3')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(saveProbeSettings).toHaveBeenCalledWith({ enabled: true, recovery_cron: '*/15 * * * *', recovery_successes: 3 })
  expect(wrapper.emitted('saved')).toHaveLength(1)
})

it('keeps saving disabled when settings could not be read', async () => {
  getProbeSettings.mockRejectedValue(new Error('offline'))
  const wrapper = open()
  await flushPromises()
  expect(wrapper.get('[role=alert]').exists()).toBe(true)
  await wrapper.get('form').trigger('submit')
  expect(saveProbeSettings).not.toHaveBeenCalled()
})
