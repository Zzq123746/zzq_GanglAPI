import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import { useQualityLimits } from '../useQualityLimits'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ default: { get } }))

it('updates live limits independently, keeps the last good snapshot and stops polling while hidden', async () => {
  vi.useFakeTimers()
  let hidden = false
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  const sync = vi.fn()
  const limit = { Model: 'gpt-6.3-astra', Kind: 'fingerprint', Blocked: true, Wide: false }
  get.mockResolvedValueOnce({ data: { 190: [limit] } })
    .mockRejectedValueOnce(new Error('transient'))
    .mockResolvedValueOnce({ data: { 190: [{ ...limit, AllModels: true }] } })
    .mockResolvedValueOnce({ data: { 190: [{ ...limit, Wide: true }] } })
    .mockResolvedValueOnce({ data: {} })
  const wrapper = mount(defineComponent({
    setup: () => useQualityLimits(() => true, sync),
    template: '<div>{{ limits[190]?.[0]?.Model }}</div>'
  }))
  try {
    await flushPromises()
    expect(wrapper.text()).toBe(limit.Model)
    await vi.advanceTimersByTimeAsync(5000)
    expect(wrapper.text()).toBe(limit.Model)
    hidden = true
    await vi.advanceTimersByTimeAsync(10000)
    expect(get).toHaveBeenCalledTimes(2)
    hidden = false
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(sync).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(5000)
    expect(sync).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(5000)
    expect(wrapper.text()).toBe('')
    expect(sync).toHaveBeenCalledTimes(2)
  } finally {
    wrapper.unmount()
    vi.useRealTimers()
    vi.restoreAllMocks()
  }
})
