import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import HomeModelShowcase from '../HomeModelShowcase.vue'
import { homeModelCatalog } from '@/constants/homeModelCatalog'
import zh from '@/i18n/locales/zh/homeModels'
import en from '@/i18n/locales/en/homeModels'
import zhExperience from '@/i18n/locales/zh/experience'
import { useAppStore } from '@/stores/app'
import { MODEL_CATALOG_CHANGED } from '@/utils/modelCatalogSync'

const { fetchModels, fetchMatrix, fetchProbes, fetchPublicProbes } = vi.hoisted(() => ({ fetchModels: vi.fn(), fetchMatrix: vi.fn(), fetchProbes: vi.fn(), fetchPublicProbes: vi.fn() }))
vi.mock('@/api/modelPlaza', () => ({ getHomeModelPricing: fetchModels }))
vi.mock('@/api/channelMonitorV2', () => ({ getMatrix: fetchMatrix }))
vi.mock('@/api/channelMonitor', () => ({ list: fetchProbes, listPublicHomepage: fetchPublicProbes }))
vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, values: Record<string, unknown> = {}) => {
    const message = key.split('.').reduce<unknown>((value, segment) => (value as Record<string, unknown>)?.[segment], { homeModels: zh, ...zhExperience })
    return typeof message === 'string' ? message.replace(/\{(\w+)\}/g, (_, name: string) => String(values[name])) : key
  } }),
}))
const wrappers: ReturnType<typeof mount>[] = []
function render(enabled = true) {
  const wrapper = mount(HomeModelShowcase, { props: { enabled }, global: { plugins: [createPinia()], stubs: { RouterLink: RouterLinkStub } } })
  wrappers.push(wrapper)
  return wrapper
}
function ids(wrapper: ReturnType<typeof render>) { return wrapper.findAll('.model-card').map(card => card.attributes('data-model-id')) }
afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()); vi.clearAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals() })

const defaultCatalog = () => ({ groups: [{
  id: 1, name: 'Standard', platform: 'composite', rate_multiplier: 1,
  models: [
    ['gpt-6-astra', 'openai'], ['gpt-6.1-sol', 'openai'], ['gpt-6.1-terra', 'openai'],
    ['gpt-6-luna', 'openai'], ['gpt-5.6-sol', 'openai'],
    ['claude-opus-5-5', 'anthropic'], ['claude-sonnet-5-5', 'anthropic'], ['gemini-4-carbon', 'gemini'],
  ].map(([name, platform]) => ({ name, platform, pricing: null })),
}] })
beforeEach(() => { fetchModels.mockReset().mockResolvedValue(defaultCatalog()); fetchMatrix.mockReset(); fetchProbes.mockReset(); fetchPublicProbes.mockReset().mockResolvedValue({ items: [] }) })

describe('homepage model families', () => {
  it('shows explicitly public health to visitors even while prices require login', async () => {
    fetchPublicProbes.mockResolvedValue({ items: [{ id: -1, provider: 'openai', name: 'gpt-6-astra', primary_model: 'gpt-6-astra',
      group_name: '', public_on_homepage: true, availability_7d: 98, primary_latency_ms: 300,
      timeline: [{ checked_at: '2026-12-03T10:00:00Z', status: 'operational' }] }] })
    const wrapper = render(false)
    useAppStore().cachedPublicSettings = { channel_monitor_enabled: true, channel_monitor_mode: 'v1' } as ReturnType<typeof useAppStore>['cachedPublicSettings']
    await wrapper.setProps({ loginRequired: true })
    await flushPromises()
    expect(wrapper.get('[data-model-id="gpt-6-astra"] .model-health-history').text()).toContain('98.0%')
    expect(wrapper.text()).toContain(zh.loginForPrices)
    expect(fetchModels).not.toHaveBeenCalled()
    expect(fetchProbes).not.toHaveBeenCalled()
    expect(fetchMatrix).not.toHaveBeenCalled()
    expect(wrapper.find('.model-site-price').exists()).toBe(false)
  })

  it('keeps public health visible when the signed-in account has no priced groups', async () => {
    fetchModels.mockResolvedValue({ groups: [] })
    fetchProbes.mockResolvedValue({ items: [] })
    fetchPublicProbes.mockResolvedValue({ items: [{ id: -1, provider: 'openai', primary_model: 'gpt-6-astra', group_name: '',
      public_on_homepage: true, availability_7d: 98, primary_latency_ms: 300,
      timeline: [{ checked_at: '2026-12-03T10:00:00Z', status: 'operational' }] }] })
    const wrapper = render()
    useAppStore().cachedPublicSettings = { channel_monitor_enabled: true, channel_monitor_mode: 'v1' } as ReturnType<typeof useAppStore>['cachedPublicSettings']
    await wrapper.setProps({ viewerId: 8 })
    await flushPromises()
    expect(wrapper.get('[data-model-id="gpt-6-astra"] .model-health-history').text()).toContain('98.0%')
    expect(wrapper.find('.model-site-price').exists()).toBe(false)
  })
  it.each([
    { rate: 1, badge: '比官方价低 85.71%', strike: true },
    { rate: .5, badge: '比官方价低 92.85%', strike: true },
    { rate: 2, badge: '比官方价低 71.42%', strike: true },
  ])('applies the confirmed 1/7 comparison rule when the account rate is $rate', async ({ rate, badge, strike }) => {
    fetchModels.mockResolvedValue({
      groups: [{
        id: 1, name: 'Standard', rate_multiplier: 1, user_rate_multiplier: rate,
        models: [{ name: 'gpt-6.1-terra', pricing: { billing_mode: 'token', input_price: 1e-6, output_price: 5e-6 } }],
      }],
      official_pricing: { 'gpt-6.1-terra': { input_price: 1e-6, output_price: 5e-6 } },
    })
    const wrapper = render()
    await flushPromises()
    const card = wrapper.get('[data-model-id="gpt-6.1-terra"]')
    expect(card.findAll('.model-reference-price .price-amount').map(cell => cell.text())).toEqual(['$1.00', '$5.00'])
    expect(card.findAll('.model-site-price .price-amount').map(cell => cell.text())).toEqual([
      `$${rate.toFixed(2)}`, `$${(5 * rate).toFixed(2)}`,
    ])
    expect(card.text()).not.toContain(zh.rateLabel)
    expect(card.find('.model-discount').exists()).toBe(badge != null)
    if (badge) expect(card.get('.model-discount').text()).toBe(badge)
    expect(card.find('.model-reference-price.is-discounted').exists()).toBe(strike)
  })

  it('refreshes visible prices, avoids overlapping requests and pauses when offscreen', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const observers = new Map<Element, (entries: Partial<IntersectionObserverEntry>[]) => void>()
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe = (target: Element) => { observers.set(target, this.callback) }
      disconnect = vi.fn()
      unobserve = vi.fn()
    })
    const quote = (price: number, officialInput = 10e-6) => ({
      groups: [{ id: 1, name: 'Standard', rate_multiplier: 1, models: [{ name: 'gpt-6-astra', pricing: { billing_mode: 'token', input_price: price, output_price: 5e-6 } }] }],
      official_pricing: { 'gpt-6-astra': { input_price: officialInput, output_price: 50e-6 } },
    })
    fetchModels.mockResolvedValue(quote(1e-6))
    const wrapper = render()
    await flushPromises()
    const target = wrapper.get('#models').element
    const notify = observers.get(target)!
    notify([{ target, isIntersecting: true }])
    await flushPromises()
    expect(wrapper.get('.model-discount').text()).toBe('比官方价低 98.57%')
    let resolveNext!: (value: ReturnType<typeof quote>) => void
    fetchModels.mockImplementationOnce(() => new Promise(resolve => { resolveNext = resolve }))
    await vi.advanceTimersByTimeAsync(5_000)
    const requests = fetchModels.mock.calls.length
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(fetchModels).toHaveBeenCalledTimes(requests)
    resolveNext(quote(2e-6))
    await flushPromises()
    expect(wrapper.get('[data-model-id="gpt-6-astra"] .model-prices').text()).toContain('$2.00')
    expect(wrapper.get('.model-discount').text()).toBe('比官方价低 97.14%')
    fetchModels.mockResolvedValue(quote(2e-6, 20e-6))
    await vi.advanceTimersByTimeAsync(5_000)
    await flushPromises()
    expect(wrapper.get('.model-discount').text()).toBe('比官方价低 98.57%')
    const updatedRequests = fetchModels.mock.calls.length
    notify([{ target, isIntersecting: false }])
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(fetchModels).toHaveBeenCalledTimes(updatedRequests)
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('does not show the previous account price when its pending response finishes after switching accounts', async () => {
    let finish!: (value: unknown) => void
    fetchModels.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    await wrapper.setProps({ viewerId: 2 })
    await flushPromises()
    expect(fetchModels.mock.calls[0][0].signal.aborted).toBe(true)
    finish({ groups: [{ id: 1, name: 'Old account', rate_multiplier: 1, models: [{ name: 'gpt-6-astra', pricing: { input_price: 99e-6, output_price: 99e-6 } }] }] })
    await flushPromises()
    expect(wrapper.text()).not.toContain('$99.00')
  })

  it('compares each token price with its catalog reference and removes tier prices when access is revoked', async () => {
    fetchModels.mockResolvedValue({
      groups: [{
        id: 1, name: 'Hidden group', rate_multiplier: .1,
        models: [{
          name: 'gpt-6-astra',
          pricing: {
            billing_mode: 'token', input_price: 10e-6, output_price: 50e-6, cache_read_price: 1e-6,
            cache_write_price: 12.5e-6, cache_write_1h_price: 12.5e-6, cache_write_12h_price: 25e-6,
            intervals: [
              { min_tokens: 0, max_tokens: 272000 },
              { min_tokens: 272000, max_tokens: null, input_multiplier: 2, output_multiplier: 1.5 },
            ],
          },
        }],
      }],
      official_pricing: { 'gpt-6-astra': { input_price: 10e-6, output_price: 50e-6, cache_read_price: 1e-6, cache_write_price: 12.5e-6 } },
    })
    const wrapper = render()
    await flushPromises()
    const card = wrapper.get('[data-model-id="gpt-6-astra"]')
    const prices = card.get('.model-prices')
    expect(card.get('.model-price-unit').text()).toBe('美元 / 百万 Token')
    expect(prices.findAll('.model-price-row').map(row => [
      row.get('dt').text(), row.get('.model-site-price .price-amount').text(), row.get('.model-reference-price .price-amount').text(),
    ])).toEqual([
      ['输入', '$1.00', '$10.00'],
      ['输出', '$5.00', '$50.00'],
    ])
    expect(prices.text()).not.toContain('缓存读取')
    expect(card.get('.model-discount').text()).toBe('比官方价低 98.57%')
    expect(card.get('.model-price-heading').text()).toContain('本站价')
    expect(card.findAll('.model-reference-price > :first-child').map(label => label.text())).toEqual(['官方价', '官方价'])
    expect(card.findAll('.model-price-row dd > :first-child').every(price => price.classes().includes('model-site-price'))).toBe(true)
    expect(card.findAll('.model-reference-price.is-discounted')).toHaveLength(2)
    expect(card.text()).not.toContain('Hidden group')
    expect(card.text()).not.toContain('缓存写入')
    await card.get('.tier-trigger').trigger('click')
    await flushPromises()
    expect(card.classes()).toContain('deal-settled')
    expect(card.element.parentElement?.classList.contains('tier-open')).toBe(true)
    expect(document.querySelector('.tier-popover')?.textContent).toContain('$7.50')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(card.element.parentElement?.classList.contains('tier-open')).toBe(false)
    // Focus leaving a card after interaction must not arm its entrance again.
    await card.trigger('focusout')
    expect(card.classes()).toContain('deal-settled')
    await card.get('.tier-trigger').trigger('click')
    await flushPromises()
    await wrapper.setProps({ enabled: false, loginRequired: true })
    await flushPromises()
    expect(document.querySelector('.tier-popover')).toBeNull()
    expect(wrapper.find('.model-card').exists()).toBe(false)
    expect(wrapper.text()).toContain(zh.loginForPrices)
  })

  it('hides the group name and multiplier while showing adjusted prices and billing conditions', async () => {
    fetchModels.mockResolvedValue({ groups: [{ id: 1, name: 'Standard', rate_multiplier: .71, models: [{ name: 'gpt-6-astra', pricing: { billing_mode: 'token', input_price: 1e-6, output_price: 2e-6, cache_read_price: .1e-6, intervals: [{ min_tokens: 0, max_tokens: 1000, input_price: 1e-6, output_price: 2e-6 }] } }] }] })
    const wrapper = render()
    await flushPromises()
    const card = wrapper.get('[data-model-id="gpt-6-astra"]')
    expect(card.find('.model-group').exists()).toBe(false)
    expect(card.text()).not.toContain('Standard')
    expect(card.find('.model-rate').exists()).toBe(false)
    expect(card.text()).not.toContain(zh.rateLabel)
    expect(card.text()).not.toContain('×0.71')
    expect(card.text()).not.toContain('7.1折')
    expect(card.find('.model-discount').exists()).toBe(false)
    expect(card.find('.model-price-track').exists()).toBe(false)
    expect(card.get('.model-billing-tags').text()).toContain('阶梯计费')
    expect(card.get('.model-prices').text()).toContain('$0.71')
    expect(card.findAll('.model-reference-price .price-amount').map(cell => cell.text())).toEqual(['—', '—'])
    expect(fetchMatrix).not.toHaveBeenCalled()
    expect(fetchProbes).not.toHaveBeenCalled()
  })

  it('loads authorized monitoring only when enabled and discards an in-flight result after sign-out', async () => {
    let finish!: (value: unknown) => void
    fetchMatrix.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    await flushPromises()
    const store = useAppStore()
    store.cachedPublicSettings = { channel_monitor_enabled: true, channel_monitor_mode: 'v2' } as typeof store.cachedPublicSettings
    await wrapper.setProps({ viewerId: 1 })
    await flushPromises()
    expect(fetchMatrix).toHaveBeenCalledTimes(1)
    const signal = fetchMatrix.mock.calls[0][3] as AbortSignal
    expect(fetchMatrix.mock.calls[0][2]).toBe(false)
    await wrapper.setProps({ viewerId: undefined })
    expect(signal.aborted).toBe(true)
    finish({ items: [], coverage: {} })
    await flushPromises()
    expect(wrapper.text()).toContain(zh.monitorLogin)
    expect(wrapper.find('.model-health-history').exists()).toBe(false)
  })

  it('refreshes configured probes on focus and while visible, including models in composite groups', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const observers = new Map<Element, (entries: Partial<IntersectionObserverEntry>[]) => void>()
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe = (target: Element) => { observers.set(target, this.callback) }
      disconnect = vi.fn()
      unobserve = vi.fn()
    })
    fetchProbes.mockResolvedValue({ items: [] })
    const wrapper = render()
    await flushPromises()
    useAppStore().cachedPublicSettings = { channel_monitor_enabled: true, channel_monitor_mode: 'v1' } as ReturnType<typeof useAppStore>['cachedPublicSettings']
    await wrapper.setProps({ viewerId: 1 })
    await flushPromises()
    const card = () => wrapper.get('[data-model-id="gpt-6-astra"]')
    expect(card().text()).toContain(zh.monitorNotConfigured)
    const target = wrapper.get('#models').element
    observers.get(target)!([{ target, isIntersecting: true }])
    await flushPromises()
    const probe = { primary_model: 'gpt-6-astra', provider: 'openai', group_name: 'Standard',
      primary_latency_ms: 1200, availability_7d: 99.5, extra_models: [], timeline: [] }
    fetchProbes.mockResolvedValue({ items: [probe] })
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(card().text()).toContain(zh.monitorAwaitingCheck)
    const result = { items: [{ ...probe, timeline: [{ checked_at: '2026-12-03T00:00:00Z', status: 'operational' }] }] }
    let finish!: (value: typeof result) => void
    fetchProbes.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await vi.advanceTimersByTimeAsync(30_000)
    const calls = fetchProbes.mock.calls.length
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(fetchProbes).toHaveBeenCalledTimes(calls)
    finish(result)
    await flushPromises()
    expect(card().get('.model-health-history').text()).toContain('99.5%')
    expect(card().get('.model-metrics').text()).toContain('1.20 s')
    observers.get(target)!([{ target, isIntersecting: false }])
    await vi.advanceTimersByTimeAsync(60_000)
    expect(fetchProbes).toHaveBeenCalledTimes(calls)
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('keeps monitoring visible during price polling and a slow background monitoring refresh', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const observers = new Map<Element, (entries: Partial<IntersectionObserverEntry>[]) => void>()
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private callback: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe = (target: Element) => { observers.set(target, this.callback) }
      disconnect = vi.fn()
      unobserve = vi.fn()
    })
    // Every price refresh creates fresh objects and may reorder otherwise identical models.
    fetchModels.mockImplementation(() => {
      const response = defaultCatalog()
      if (fetchModels.mock.calls.length % 2) response.groups[0].models.reverse()
      return Promise.resolve(response)
    })
    const probe = { primary_model: 'gpt-6-astra', provider: 'openai', group_name: 'Standard',
      primary_latency_ms: 5820, availability_7d: 96.4, extra_models: [],
      timeline: [{ checked_at: '2026-12-03T12:29:00+08:00', status: 'operational' }] }
    fetchProbes.mockResolvedValue({ items: [probe] })
    const wrapper = render()
    await flushPromises()
    useAppStore().cachedPublicSettings = { channel_monitor_enabled: true, channel_monitor_mode: 'v1' } as ReturnType<typeof useAppStore>['cachedPublicSettings']
    await wrapper.setProps({ viewerId: 1 })
    await flushPromises()
    const target = wrapper.get('#models').element
    observers.get(target)!([{ target, isIntersecting: true }])
    await flushPromises()
    const card = () => wrapper.get('[data-model-id="gpt-6-astra"]')
    const history = card().get('.model-health-history').element
    const initialCalls = fetchProbes.mock.calls.length
    const signal = fetchProbes.mock.calls.at(-1)![0].signal as AbortSignal
    let finish!: (value: { items: typeof probe[] }) => void
    fetchProbes.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    for (let i = 0; i < 5; i++) {
      await vi.advanceTimersByTimeAsync(5_000)
      await flushPromises()
      expect(card().get('.model-health-history').element).toBe(history)
      expect(card().text()).toContain('96.4%')
      expect(card().text()).not.toContain(zh.loadingMonitor)
      expect(fetchProbes).toHaveBeenCalledTimes(initialCalls)
      expect(signal.aborted).toBe(false)
    }
    await vi.advanceTimersByTimeAsync(5_000)
    expect(fetchProbes).toHaveBeenCalledTimes(initialCalls + 1)
    expect(card().get('.model-health-history').element).toBe(history)
    expect(card().text()).toContain('96.4%')
    finish({ items: [{ ...probe, availability_7d: 97.5, primary_latency_ms: 6100 }] })
    await flushPromises()
    expect(card().get('.model-health-history').element).toBe(history)
    expect(card().text()).toContain('97.5%')
    expect(card().text()).toContain('6.10 s')
    await wrapper.setProps({ viewerId: undefined })
    expect(signal.aborted).toBe(true)
    expect(wrapper.find('.model-health-history').exists()).toBe(false)
    await flushPromises()
    expect(card().text()).toContain(zh.monitorLogin)
  })

  it('shows exactly the plaza models including newly added GPT versions', async () => {
    const names = ['gpt-6-astra', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6.1-terra', 'gpt-6-luna']
    fetchModels.mockResolvedValue({ groups: [{ id: 1, name: 'Standard', platform: 'openai', rate_multiplier: 1,
      models: names.map(name => ({ name, platform: 'openai', pricing: { input_price: 1e-6, output_price: 5e-6 } })),
    }] })
    const wrapper = render()
    await flushPromises()
    expect(ids(wrapper)).toEqual(['gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6.1-terra', 'gpt-6-astra', 'gpt-6-luna'])
    expect(wrapper.text()).not.toContain('gpt-6.1-sol')
    expect(wrapper.text()).not.toContain('gpt-5.6-sol')
    expect(wrapper.get('.models-count').text()).toBe('5 个模型')
    expect(fetchModels).toHaveBeenCalledWith({ signal: expect.any(AbortSignal) })
  })

  it('shows an empty catalog without leftover editorial models', async () => {
    fetchModels.mockResolvedValue({ groups: [] })
    const wrapper = render()
    await flushPromises()
    expect(ids(wrapper)).toEqual([])
    expect(wrapper.get('.models-empty').text()).toContain(zh.catalogEmpty)
    expect(wrapper.text()).not.toContain('$')
  })

  it('immediately synchronizes model additions, removals and prices after a save', async () => {
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private notify: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe(target: Element) { this.notify([{ target, isIntersecting: true }]) }
      disconnect = vi.fn()
      unobserve = vi.fn()
    })
    const response = (names: string[], input = 1e-6) => ({ groups: [{
      id: 1, name: 'Standard', platform: 'openai', rate_multiplier: 1,
      models: names.map(name => ({
        name, platform: 'openai', pricing: { billing_mode: 'token', input_price: input, output_price: 5e-6 },
        official_pricing: { input_price: 10e-6, output_price: 50e-6 },
      })),
    }] })
    fetchModels.mockResolvedValue(response(['gpt-6-astra', 'gpt-old']))
    const wrapper = render()
    await flushPromises()
    const first = wrapper.get('[data-model-id="gpt-6-astra"]').element
    fetchModels.mockResolvedValue(response(['gpt-6-astra', 'gpt-6.2-astra', 'gpt-6.2-sol'], 2e-6))
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(ids(wrapper)).toEqual(['gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6-astra'])
    expect(wrapper.get('[data-model-id="gpt-6-astra"]').element).toBe(first)
    expect(wrapper.get('[data-model-id="gpt-6-astra"] .model-site-price .price-amount').text()).toBe('$2.00')
    expect(wrapper.get('[data-model-id="gpt-6-astra"] .model-discount').text()).toBe('比官方价低 97.14%')
    fetchModels.mockResolvedValue({ groups: [] })
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(ids(wrapper)).toEqual([])
    fetchModels.mockResolvedValue(response(['gpt-returned']))
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(ids(wrapper)).toEqual(['gpt-returned'])
  })

  it('keeps newly configured vendors accessible and falls back when the selected family is removed', async () => {
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private notify: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe(target: Element) { this.notify([{ target, isIntersecting: true }]) }
      disconnect = vi.fn()
      unobserve = vi.fn()
    })
    const wrapper = render()
    await flushPromises()
    await wrapper.findAll('.models-filters button')[1].trigger('click')
    fetchModels.mockResolvedValue({ groups: [{ id: 1, name: 'New', platform: 'deepseek', rate_multiplier: 1,
      models: [{ name: 'deepseek-new', platform: 'deepseek', pricing: { input_price: 1e-6, output_price: 5e-6 } }],
    }] })
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(wrapper.findAll('.models-filters button').map(button => button.text())).toContain('其他模型')
    expect(ids(wrapper)).toEqual(['deepseek-new'])
    expect(wrapper.get('.models-filters button[aria-pressed="true"]').text()).toBe('其他模型')
  })

  it('uses the plaza reference on a visible model without a site quote', async () => {
    fetchModels.mockResolvedValue({
      groups: [{ id: 1, name: 'Standard', platform: 'openai', rate_multiplier: 1, models: [{
        name: 'gpt-6.2-sol', platform: 'openai', pricing: null,
        official_pricing: { input_price: 2e-6, output_price: 10e-6 },
      }] }],
      official_pricing: { 'gpt-6.2-sol': { input_price: 99e-6, output_price: 999e-6 } },
    })
    const wrapper = render()
    await flushPromises()
    const card = wrapper.get('[data-model-id="gpt-6.2-sol"]')
    expect(card.get('.model-price-unlisted').text()).toBe(zh.unlisted)
    expect(card.findAll('.model-reference-price .price-amount').map(cell => cell.text())).toEqual(['$2.00', '$10.00'])
    expect(card.findAll('.model-site-price .price-amount').map(cell => cell.text())).toEqual(['—', '—'])
    expect(card.find('.model-discount').exists()).toBe(false)
    expect(card.find('.tier-trigger').exists()).toBe(false)
    await wrapper.setProps({ enabled: false, loginRequired: true })
    expect(ids(wrapper)).toEqual([])
    expect(wrapper.text()).toContain(zh.loginForPrices)
  })

  it('uses the first group in plaza display order, including custom rates, and clears prices when access changes', async () => {
    const model = { name: 'gpt-6-astra', pricing: { billing_mode: 'token', input_price: .000002, output_price: .000008 } }
    fetchModels.mockResolvedValue({ groups: [
      { id: 7, name: 'Standard', rate_multiplier: 1, models: [model] },
      { id: 8, name: 'Member', rate_multiplier: 1, user_rate_multiplier: .5, models: [model] },
    ] })
    const wrapper = render()
    await flushPromises()
    const card = wrapper.get('[data-model-id="gpt-6-astra"]')
    expect(card.find('select').exists()).toBe(false)
    expect(card.text()).toContain('$4.00')
    expect(card.text()).not.toContain('$8.00')
    expect(card.text()).not.toContain('Standard')
    await wrapper.setProps({ enabled: false, loginRequired: true })
    expect(wrapper.text()).toContain(zh.loginForPrices)
    expect(wrapper.find('.model-card').exists()).toBe(false)
  })

  it('offers exactly three series and displays the cards for each selected family', async () => {
    const wrapper = render()
    await flushPromises()
    const initialIds = ids(wrapper)
    const filters = wrapper.findAll('.models-filters button')
    expect(filters.map(filter => filter.text())).toEqual(['GPT 系列', 'Claude 系列', 'Gemini 系列'])
    const [gpt, claude, gemini] = filters
    expect(gpt.attributes('aria-pressed')).toBe('true')
    await claude.trigger('click')
    expect(ids(wrapper)).toEqual(['claude-opus-5-5', 'claude-sonnet-5-5'])
    expect(claude.attributes('aria-pressed')).toBe('true')
    expect(gpt.attributes('aria-pressed')).toBe('false')
    await gemini.trigger('click')
    expect(ids(wrapper)).toEqual(['gemini-4-carbon'])
    expect(gemini.attributes('aria-pressed')).toBe('true')
    await gpt.trigger('click')
    expect(ids(wrapper)).toEqual(initialIds)
  })

  it('breaks equal-rate group ties by name just like the plaza without mixing their prices', async () => {
    fetchModels.mockResolvedValue({ groups: [
      { id: 1, name: 'Z group', rate_multiplier: .5, models: [
        { name: 'gpt-6-astra', pricing: { billing_mode: 'token', input_price: 1e-6, output_price: 2e-6 } },
      ] },
      { id: 2, name: 'A group', rate_multiplier: 1, user_rate_multiplier: .5, models: [
        { name: 'gpt-6-astra', pricing: { billing_mode: 'token', input_price: 3e-6, output_price: 9e-6 } },
      ] },
    ] })
    const wrapper = render()
    await flushPromises()
    const prices = wrapper.get('[data-model-id="gpt-6-astra"] .model-prices').text()
    expect(prices).toContain('$1.50')
    expect(prices).toContain('$4.50')
    expect(prices).not.toContain('$0.50')
  })

  it('searches identifiers and the translated concrete capabilities, with a working empty state', async () => {
    const wrapper = render()
    await flushPromises()
    const initialIds = ids(wrapper)
    const search = wrapper.get('input[type="search"]')
    await search.setValue('  GPT-6.1  ')
    expect(ids(wrapper)).toEqual(['gpt-6.1-sol', 'gpt-6.1-terra'])
    await search.setValue('技术图纸')
    expect(ids(wrapper)).toEqual(['gpt-6.1-terra'])
    await search.setValue('多步推理')
    expect(ids(wrapper)).toEqual(['gpt-6-astra'])
    expect(wrapper.get('.model-card').text()).not.toContain('多步推理')
    await search.setValue('gemini')
    expect(wrapper.find('.model-card').exists()).toBe(false)
    expect(wrapper.get('.models-empty').text()).toContain(zh.noResults)
    await wrapper.get('.models-empty button').trigger('click')
    expect(ids(wrapper)).toEqual(initialIds)
  })

  it('shows the model identity without descriptions, badges or tags', async () => {
    const wrapper = render()
    await flushPromises()
    const luna = wrapper.get('[data-model-id="gpt-6-luna"]')
    expect(luna.get('h3').text()).toBe('gpt-6-luna')
    expect(luna.get('.model-provider').text()).toBe('OpenAI')
    expect(wrapper.find('.model-description').exists()).toBe(false)
    expect(wrapper.find('.model-purpose').exists()).toBe(false)
    expect(wrapper.find('.model-flagship').exists()).toBe(false)
    expect(wrapper.find('.models-footnote').exists()).toBe(false)
  })

  it('keeps the current search until the visitor switches to a different family', async () => {
    const wrapper = render()
    await flushPromises()
    const [gpt, claude] = wrapper.findAll('.models-filters button')
    const search = wrapper.get<HTMLInputElement>('input[type="search"]')
    await search.setValue('terra')
    await gpt.trigger('click')
    expect(search.element.value).toBe('terra')
    await claude.trigger('click')
    expect(search.element.value).toBe('')
    expect(ids(wrapper)).toContain('claude-sonnet-5-5')
  })

  it('offers only internal links and hides the catalog when the plaza is disabled', () => {
    const wrapper = render(false)
    expect(ids(wrapper)).toEqual([])
    expect(wrapper.text()).toContain(zh.catalogDisabled)
    expect(wrapper.findAll('a[href^="http"], a[target="_blank"]')).toHaveLength(0)
    const links = wrapper.findAllComponents(RouterLinkStub)
    expect(links).toHaveLength(1)
    expect(links[0].props('to')).toBe('/docs/quickstart')
    expect(wrapper.find('.models-grid').exists()).toBe(false)
    expect(fetchModels).not.toHaveBeenCalled()
  })

  it('has distinct translated descriptions in both locales', () => {
    expect(new Set(homeModelCatalog.map(card => card.id)).size).toBe(homeModelCatalog.length)
    for (const messages of [zh, en]) {
      const descriptions = homeModelCatalog.map(card => {
        const key = card.descriptionKey.split('.').at(-1)!
        const value = (messages.descriptions as Record<string, string>)[key]
        expect(value).toMatch(/\S/)
        for (const tag of card.tagKeys) expect((messages.tags as Record<string, string>)[tag.split('.').at(-1)!]).toBeTruthy()
        return value
      })
      expect(new Set(descriptions).size).toBe(homeModelCatalog.length)
    }
  })
})
