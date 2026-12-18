import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useAppStore } from '@/stores/app'
import VersionBadge from '../VersionBadge.vue'

const { checkUpdates, performUpdate, auth } = vi.hoisted(() => ({
  checkUpdates: vi.fn(), performUpdate: vi.fn(), auth: { isAdmin: true },
}))
vi.mock('@/stores', async () => ({ useAuthStore: () => auth, useAppStore: (await import('@/stores/app')).useAppStore }))
vi.mock('@/api/admin/system', () => ({ checkUpdates, performUpdate }))
vi.mock('@/api/auth', () => ({ getPublicSettings: vi.fn() }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: false, copyToClipboard: vi.fn() }) }))
vi.mock('@/i18n', () => ({ i18n: { global: { t: (key: string) => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const info = {
  current_version: '0.2.29', latest_version: '0.2.29', has_update: false,
  update_mode: 'managed', managed_update: { state: 'idle' },
}
const upgrade = { ...info, latest_version: '0.2.30', has_update: true }

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers()
  sessionStorage.clear()
  auth.isAdmin = true
  setActivePinia(createPinia())
  checkUpdates.mockReset().mockResolvedValue(info)
  performUpdate.mockReset()
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('managed update detection', () => {
  it('refreshes the visible admin badge and never initiates installation', async () => {
    const visibility = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const wrapper = mount(VersionBadge)
    await flushPromises()
    expect(checkUpdates).toHaveBeenCalledOnce()
    visibility.mockReturnValue(true)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(checkUpdates).toHaveBeenCalledOnce()
    visibility.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(checkUpdates).toHaveBeenCalledTimes(2)
    checkUpdates.mockResolvedValue(upgrade)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(wrapper.get('button').attributes('title')).toBe('version.updateAvailable')
    expect(performUpdate).not.toHaveBeenCalled()
    wrapper.unmount()
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(60_000)
    expect(checkUpdates).toHaveBeenCalledTimes(3)
  })

  it('keeps the dropdown and badge consistent while the panel polls', async () => {
    const wrapper = mount(VersionBadge)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    checkUpdates.mockResolvedValue(upgrade)
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.text()).toContain('v0.2.30')
    expect(wrapper.text()).toContain('version.updateNow')
    expect(useAppStore().hasUpdate).toBe(true)
    expect(performUpdate).not.toHaveBeenCalled()
  })

  it('labels cloud progress without enabling installation and alerts once per incident', async () => {
    const cloud = { ...info, current_version: '0.2.29-r73', latest_version: '0.2.29-r73',
      managed_update: { state: 'idle', sync: { phase: 'testing', official_version: 'v0.2.30', run_id: 33 } } }
    checkUpdates.mockResolvedValue(cloud)
    const wrapper = mount(VersionBadge)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('v0.2.29-r73')
    expect(wrapper.text()).toContain('v0.2.30')
    expect(wrapper.text()).toContain('version.sync.testing')
    expect(wrapper.get('a').attributes('href')).toBe('https://github.com/Zzq123746/zzq_GanglAPI/actions/runs/33')
    expect(wrapper.text()).not.toContain('version.updateNow')
    checkUpdates.mockResolvedValue({ ...cloud, managed_update: { state: 'idle', sync: { phase: 'conflict' } } })
    await vi.advanceTimersByTimeAsync(4100)
    expect(wrapper.get('[role="alert"]').text()).toContain('version.sync.conflict')
    expect(useAppStore().toasts).toHaveLength(1)
    expect(performUpdate).not.toHaveBeenCalled()
  })

  it('keeps an old successful check quiet when the published release is current', async () => {
    checkUpdates.mockResolvedValue({ ...info, current_version: '0.2.30-r75', latest_version: '0.2.30-r75',
      managed_update: { state: 'idle', watchdog: 'enabled', sync: {
        phase: 'ready', official_version: 'v0.2.30', cloud_at: '2026-12-18T00:25:18Z', checked_at: '2026-12-18T03:48:00Z'
      } } })
    const wrapper = mount(VersionBadge)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('version.sync.ready')
    expect(wrapper.text()).toContain('version.watchdog.enabled')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(useAppStore().toasts).toHaveLength(0)
  })

  it('does not replay a delay toast on reload, and alerts again after recovery', async () => {
    const cloud = (phase: string, run_id = 30) => ({ ...info, managed_update: {
      state: 'idle', sync: { phase, official_version: 'v0.2.30', run_id }
    } })
    checkUpdates.mockResolvedValue(cloud('delayed'))
    const first = mount(VersionBadge)
    await flushPromises()
    expect(useAppStore().toasts).toHaveLength(1)
    first.unmount()
    setActivePinia(createPinia())
    checkUpdates.mockResolvedValueOnce(cloud('checking')).mockResolvedValue(cloud('delayed', 31))
    const second = mount(VersionBadge)
    await flushPromises()
    await second.get('button').trigger('click')
    await flushPromises()
    expect(second.get('[role="alert"]').text()).toContain('version.sync.delayed')
    expect(useAppStore().toasts).toHaveLength(0)
    checkUpdates.mockResolvedValue(cloud('testing'))
    await vi.advanceTimersByTimeAsync(2000)
    checkUpdates.mockResolvedValue(cloud('delayed', 32))
    await vi.advanceTimersByTimeAsync(2000)
    expect(useAppStore().toasts).toHaveLength(1)
  })

  it('does not check for ordinary users', async () => {
    auth.isAdmin = false
    mount(VersionBadge)
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(60_000)
    expect(checkUpdates).not.toHaveBeenCalled()
  })
})
