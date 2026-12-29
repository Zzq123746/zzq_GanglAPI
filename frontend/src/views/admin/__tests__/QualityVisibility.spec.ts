import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import QualityView from '../QualityView.vue'

const app = vi.hoisted(() => ({
  cachedPublicSettings: { quality_gallery_enabled: false },
  fetchPublicSettings: vi.fn()
}))
const put = vi.hoisted(() => vi.fn())
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/api/client', () => ({
  default: {
    get: async () => ({
      data: {
        GalleryEnabled: false,
        Config: { Mode: 'observe', Models: [], Rules: [], Limit: 1000 },
        Accounts: [], States: [], Templates: [], History: [], Trend: [], Groups: {}
      }
    }),
    put
  }
}))

it('saves user visibility independently and retains the last confirmed value on error', async () => {
  const wrapper = mount(QualityView)
  try {
    await flushPromises()
    const toggle = wrapper.get('[role="switch"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    for (const enabled of [true, false]) {
      put.mockResolvedValueOnce({ data: { enabled } })
      await toggle.trigger('click')
      await flushPromises()
      expect(put).toHaveBeenLastCalledWith('/admin/quality/visibility', { enabled })
      expect(toggle.attributes('aria-checked')).toBe(String(enabled))
      expect(app.cachedPublicSettings.quality_gallery_enabled).toBe(enabled)
    }
    put.mockRejectedValueOnce(new Error('保存失败'))
    await toggle.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('保存失败')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(toggle.attributes('disabled')).toBeUndefined()
    expect(app.cachedPublicSettings.quality_gallery_enabled).toBe(false)
    expect(app.fetchPublicSettings).toHaveBeenCalledTimes(2)
  } finally {
    wrapper.unmount()
  }
})
