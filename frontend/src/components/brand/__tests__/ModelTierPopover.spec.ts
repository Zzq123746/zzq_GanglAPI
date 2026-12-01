import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ModelTierPopover from '../ModelTierPopover.vue'
import type { HomeModelPriceSummary } from '@/utils/homeModelPricing'
import zh from '@/i18n/locales/zh/homeModels'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => {
  return key.split('.').reduce<unknown>((value, part) => (value as Record<string, unknown>)?.[part], { homeModels: zh }) || key
} }) }))

const quote: HomeModelPriceSummary = {
  rows: [{ key: 'input', price: '$1.00', officialPrice: null }, { key: 'output', price: '$5.00', officialPrice: null }],
  unit: 'tokens', notes: ['tiered'], basis: 'whole_request',
  tiers: [
    { minTokens: 0, maxTokens: 272000, rows: [{ key: 'input', price: '$1.00' }, { key: 'output', price: '$5.00' }] },
    { minTokens: 272000, maxTokens: null, rows: [{ key: 'input', price: '$2.00' }, { key: 'output', price: '$7.50' }] },
  ],
}
const wrappers: ReturnType<typeof mount>[] = []
function render() {
  const wrapper = mount(ModelTierPopover, { props: { model: 'gpt-6-astra', quote }, attachTo: document.body })
  wrappers.push(wrapper)
  return wrapper
}
afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()); vi.restoreAllMocks() })

describe('model tier popover', () => {
  it('opens a context table with just the input and output prices for each tier', async () => {
    const wrapper = render()
    expect(document.querySelector('.tier-popover')).toBeNull()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    const popup = document.querySelector('.tier-popover')!
    expect(wrapper.get('button').attributes('aria-expanded')).toBe('true')
    expect(wrapper.emitted('open-change')).toEqual([[true]])
    expect(document.activeElement).toBe(popup.querySelector('.tier-close'))
    expect(popup.getAttribute('role')).toBe('dialog')
    expect(popup.textContent).toContain('0 < Token ≤ 272K')
    expect(popup.textContent).toContain('Token > 272K')
    expect(popup.textContent).toContain('$7.50')
    expect([...popup.querySelectorAll('thead th')].map(th => th.textContent)).toEqual([
      zh.contextRange, 'experience.modelPrice_input', 'experience.modelPrice_output',
    ])
    expect(popup.textContent).toContain(zh.tierWholeRequest)
    await wrapper.setProps({ quote: { ...quote, basis: 'marginal' } })
    expect(popup.textContent).toContain(zh.tierMarginal)
  })

  it('closes with Escape and the close button, restores focus and removes the popup on unmount', async () => {
    const wrapper = render()
    const trigger = wrapper.get('button')
    await trigger.trigger('click')
    await flushPromises()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(document.querySelector('.tier-popover')).toBeNull()
    expect(document.activeElement).toBe(trigger.element)
    await trigger.trigger('click')
    await flushPromises()
    ;(document.querySelector('.tier-close') as HTMLButtonElement).click()
    await flushPromises()
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(wrapper.emitted('open-change')).toEqual([[true], [false], [true], [false]])
    await trigger.trigger('click')
    await flushPromises()
    wrapper.unmount()
    expect(document.querySelector('.tier-popover')).toBeNull()
    expect(wrapper.emitted('open-change')?.at(-1)).toEqual([false])
  })
})
