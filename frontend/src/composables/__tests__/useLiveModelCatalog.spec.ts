import { effectScope, ref, type EffectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useLiveModelCatalog } from '../useLiveModelCatalog'
import { MODEL_CATALOG_CHANGED, MODEL_CATALOG_STORAGE_KEY } from '@/utils/modelCatalogSync'

let scope: EffectScope
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  scope = effectScope()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
})
afterEach(() => { scope.stop(); vi.useRealTimers(); vi.restoreAllMocks() })

describe('live model catalog refresh', () => {
  it('does not clear data or restart polling when a dependent response has the same identity', async () => {
    const catalog = ref(['gpt-6-astra'])
    const load = vi.fn().mockResolvedValue(['healthy'])
    const state = scope.run(() => useLiveModelCatalog(load, () => [JSON.stringify(catalog.value)], () => catalog.value.length > 0, () => true, 30_000))!
    await flushPromises()
    const initialSignal = load.mock.calls[0][0] as AbortSignal
    for (let i = 0; i < 5; i++) {
      await vi.advanceTimersByTimeAsync(5_000)
      catalog.value = ['gpt-6-astra']
      // Must remain visible even before the next network response could arrive.
      expect(state.data.value).toEqual(['healthy'])
      expect(state.loading.value).toBe(false)
      expect(initialSignal.aborted).toBe(false)
      await flushPromises()
    }
    expect(load).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(5_000)
    expect(load).toHaveBeenCalledTimes(2)
    catalog.value = ['gpt-6-luna']
    expect(initialSignal.aborted).toBe(true)
    expect(state.data.value).toBeNull()
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(3)
  })

  it('refreshes every five seconds when visible and immediately after same-tab or other-tab changes', async () => {
    const visible = ref(true)
    const load = vi.fn().mockResolvedValue({ models: ['gpt-6.2-astra'] })
    const state = scope.run(() => useLiveModelCatalog(load, () => [1], () => true, () => visible.value))!
    await flushPromises()
    expect(state.data.value.models).toEqual(['gpt-6.2-astra'])
    await vi.advanceTimersByTimeAsync(5_000)
    expect(load).toHaveBeenCalledTimes(2)
    load.mockResolvedValue({ models: ['gpt-6.2-sol'] })
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(state.data.value.models).toEqual(['gpt-6.2-sol'])
    window.dispatchEvent(new StorageEvent('storage', { key: MODEL_CATALOG_STORAGE_KEY, newValue: 'new-revision' }))
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(4)
    visible.value = false
    await flushPromises()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(load).toHaveBeenCalledTimes(4)
    visible.value = true
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(5)
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(load).toHaveBeenCalledTimes(5)
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(6)
    scope.stop()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('coalesces saves during a request and never displays the pre-save response', async () => {
    let finish!: (value: string[]) => void
    const load = vi.fn().mockResolvedValueOnce(['original'])
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce(['new-model'])
    const state = scope.run(() => useLiveModelCatalog(load, () => [], () => true))!
    await flushPromises()
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(2)
    finish(['old-model'])
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(3)
    expect(state.data.value).toEqual(['new-model'])
  })

  it('clears stale quotes on failure and recovers even when the catalog was empty', async () => {
    const load = vi.fn().mockResolvedValueOnce([])
      .mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(['recovered'])
    const state = scope.run(() => useLiveModelCatalog(load, () => [], () => true))!
    await flushPromises()
    expect(state.data.value).toEqual([])
    await vi.advanceTimersByTimeAsync(5_000)
    expect(state.failed.value).toBe(true)
    expect(state.data.value).toBeNull()
    await vi.advanceTimersByTimeAsync(5_000)
    expect(state.failed.value).toBe(false)
    expect(state.data.value).toEqual(['recovered'])
  })

  it('aborts prior identities and blocks late responses after sign-out or disabling the catalog', async () => {
    const viewer = ref(1)
    const enabled = ref(true)
    let finish!: (value: string[]) => void
    const load = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finish = resolve })).mockResolvedValueOnce(['user-2'])
    const state = scope.run(() => useLiveModelCatalog(load, () => [viewer.value], () => enabled.value))!
    viewer.value = 2
    await flushPromises()
    expect(load.mock.calls[0][0].aborted).toBe(true)
    finish(['private-user-1'])
    await flushPromises()
    expect(state.data.value).toEqual(['user-2'])
    enabled.value = false
    await flushPromises()
    expect(state.data.value).toBeNull()
    expect(vi.getTimerCount()).toBe(0)
    window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
    expect(load).toHaveBeenCalledTimes(2)
  })
})
