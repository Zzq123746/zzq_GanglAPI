import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ModelPlazaView from '../ModelPlazaView.vue'
import { MODEL_CATALOG_CHANGED } from '@/utils/modelCatalogSync'

const { getModelPlaza } = vi.hoisted(() => ({ getModelPlaza: vi.fn() }))
vi.mock('@/api/modelPlaza', () => ({ getModelPlaza }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 }, isAuthenticated: true }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ fetchPublicSettings: vi.fn() }) }))
vi.mock('vue-router', async original => ({ ...await original<typeof import('vue-router')>(), useRoute: () => ({ query: {} }) }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ locale: { value: 'zh' } }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { getModelPlaza.mockReset(); vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] }) })
afterEach(() => vi.useRealTimers())

describe('live model plaza', () => {
  it('reloads the same catalog after saves and remote changes', async () => {
    getModelPlaza.mockResolvedValue({ description: '', groups: [{ id: 1, models: [{ name: 'gpt-before' }] }] })
    const wrapper = mount(ModelPlazaView, { global: { stubs: { AppLayout: true, PlazaNavBar: true, ModelPlazaContent: true } } })
    await flushPromises()
    const content = wrapper.getComponent({ name: 'ModelPlazaContent' })
    expect(content.props('response').groups[0].models[0].name).toBe('gpt-before')
    getModelPlaza.mockResolvedValue({ description: '', groups: [{ id: 1, models: [{ name: 'gpt-after' }] }] })
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(content.props('response').groups[0].models[0].name).toBe('gpt-after')
    getModelPlaza.mockResolvedValue({ description: '', groups: [] })
    await vi.advanceTimersByTimeAsync(5_000)
    expect(content.props('response').groups).toEqual([])
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })
})
