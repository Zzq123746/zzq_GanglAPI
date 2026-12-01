import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import LandingIntro from '../LandingIntro.vue'

const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { experience: { skipIntro: '跳过动画' } } } })
function renderIntro() {
  const target = document.createElement('img')
  vi.spyOn(target, 'getBoundingClientRect').mockReturnValue(new DOMRect(20, 12, 28, 28))
  return mount(LandingIntro, { props: { target, logo: '/logo.svg' }, global: { plugins: [i18n] } })
}

describe('landing intro', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    sessionStorage.clear()
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    Object.defineProperties(HTMLDialogElement.prototype, {
      showModal: { configurable: true, value() { this.open = true } },
      close: { configurable: true, value() { this.open = false } }
    })
  })
  afterEach(() => {
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'close')
    sessionStorage.clear()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('aligns with the header mark, completes, and skips a repeat visit', async () => {
    const first = renderIntro()
    await nextTick()
    await nextTick()
    const dialog = first.get<HTMLDialogElement>('dialog[open]').element
    expect(dialog.getAttribute('aria-label')).toBe('连接，而不稀释')
    expect(first.findAll('.signature g')).toHaveLength(7)
    expect(dialog.style.getPropertyValue('--logo-x')).toBe('34px')
    expect(dialog.style.getPropertyValue('--logo-y')).toBe('26px')
    await vi.advanceTimersByTimeAsync(3500)
    expect(first.find('dialog[open]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(4500)
    expect(first.find('dialog').exists()).toBe(false)
    first.unmount()
    const again = renderIntro()
    await nextTick()
    expect(again.find('dialog').exists()).toBe(false)
    again.unmount()
  })
  it('can be dismissed before the signature finishes', async () => {
    const wrapper = renderIntro()
    await nextTick()
    await wrapper.get('button').trigger('click')
    expect(wrapper.find('dialog').exists()).toBe(false)
    wrapper.unmount()
  })
  it('goes directly to the page for reduced motion', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: true }))
    const wrapper = renderIntro()
    await nextTick()
    expect(wrapper.find('dialog').exists()).toBe(false)
    wrapper.unmount()
  })
})
