import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ManagedUpdatePanel from '../ManagedUpdatePanel.vue'

const { checkUpdates, performUpdate } = vi.hoisted(() => ({ checkUpdates: vi.fn(), performUpdate: vi.fn() }))
vi.mock('@/api/admin/system', () => ({ checkUpdates, performUpdate }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers()
  checkUpdates.mockReset().mockResolvedValue({ has_update: true, managed_update: { state: 'idle' } })
  performUpdate.mockReset().mockResolvedValue({ managed_update: { state: 'queued', message: 'queued' }, need_restart: false })
})
afterEach(() => vi.useRealTimers())

describe('managed update panel', () => {
  it('shows the host alert independently of the update state and clears it after recovery', async () => {
    checkUpdates.mockResolvedValueOnce({ has_update: false, managed_update: { state: 'idle', resource_alert: 'Database disk 91%' } })
    const wrapper = mount(ManagedUpdatePanel)
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Database disk 91%')
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('queues once and survives the application restart until the host reports success', async () => {
    const wrapper = mount(ManagedUpdatePanel)
    await flushPromises()
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(performUpdate).toHaveBeenCalledTimes(1)
    expect(wrapper.find('button.btn-primary').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.text()).toContain('queued')
    checkUpdates.mockResolvedValue({ has_update: true, managed_update: { state: 'running', message: 'backing up' } })
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.text()).toContain('backing up')
    checkUpdates.mockRejectedValue(new Error('network unavailable'))
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.text()).toContain('version.managedReconnecting')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    checkUpdates.mockResolvedValue({ has_update: false, managed_update: { state: 'succeeded', message: 'done' } })
    await vi.advanceTimersByTimeAsync(2000)
    expect(wrapper.text()).toContain('done')
    expect(wrapper.get('button.btn-primary').text()).toBe('version.managedReload')
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('shows a recovery failure from the host and allows a retry', async () => {
    checkUpdates.mockResolvedValue({ has_update: true, managed_update: { state: 'failed', message: 'Previous image restored' } })
    const wrapper = mount(ManagedUpdatePanel)
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Previous image restored')
    expect(wrapper.get('button.btn-primary').text()).toBe('version.updateNow')
  })

  it('does not claim success after the request fails', async () => {
    performUpdate.mockRejectedValue(new Error('Updater offline'))
    const wrapper = mount(ManagedUpdatePanel)
    await flushPromises()
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Updater offline')
    expect(wrapper.text()).not.toContain('version.managedReload')
  })
})
