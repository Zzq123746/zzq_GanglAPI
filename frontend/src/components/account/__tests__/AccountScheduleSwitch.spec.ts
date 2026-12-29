import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import AccountScheduleSwitch from '../AccountScheduleSwitch.vue'

vi.mock('@/api/client', () => ({ default: { get: vi.fn() } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const fp = { Model: 'gpt-6.2-sol', Kind: 'fingerprint', Wide: false, Blocked: true }
const art = { ...fp, Model: 'gpt-6.3-astra', Kind: 'pelican' }

it('follows the effective switch without making manual changes during automatic recovery', async () => {
  const wrapper = mount(AccountScheduleSwitch, { props: { enabled: true, pending: false, limits: [fp] } })
  const button = wrapper.get('[role="switch"]')
  expect(button.attributes('aria-checked')).toBe('true')
  expect(wrapper.text()).toContain('qualityPartial')
  await wrapper.setProps({ limits: [{ ...fp, AllModels: true }, { ...art, AllModels: true }] })
  expect(button.attributes('aria-checked')).toBe('false')
  expect(button.attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('qualityAutoPaused')
  await button.trigger('click')
  await wrapper.setProps({ limits: [art] })
  expect(button.attributes('aria-checked')).toBe('true')
  expect(button.attributes('disabled')).toBeUndefined()
  await wrapper.setProps({ limits: [{ ...fp, Blocked: false }] })
  expect(button.attributes('aria-checked')).toBe('true')
  expect(wrapper.text()).toContain('qualityReduced')
  expect(wrapper.emitted('toggle')).toBeUndefined()
  await button.trigger('click')
  expect(wrapper.emitted('toggle')).toHaveLength(1)
  wrapper.unmount()
})

it('keeps explicit account holds and the manual setting separate', async () => {
  const wrapper = mount(AccountScheduleSwitch, { props: { enabled: true, pending: false, limits: [{ ...fp, Wide: true }] } })
  const button = wrapper.get('[role="switch"]')
  expect(button.attributes('aria-checked')).toBe('false')
  await wrapper.setProps({ limits: [{ ...art, Wide: true, Kind: 'manual' }] })
  expect(wrapper.text()).toContain('qualitySource.manual')
  await wrapper.setProps({ enabled: false, limits: [] })
  expect(button.attributes('aria-checked')).toBe('false')
  expect(button.attributes('disabled')).toBeUndefined()
  expect(wrapper.emitted('toggle')).toBeUndefined()
  wrapper.unmount()
})
