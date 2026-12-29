import { mount, flushPromises } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import QualityView from '../QualityView.vue'
import apiClient from '@/api/client'

const helpers = vi.hoisted(() => ({ replace: vi.fn(), fetchPublicSettings: vi.fn() }))
vi.mock('vue-router', () => ({ useRouter: () => ({ replace: helpers.replace }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { quality_gallery_enabled: true },
  fetchPublicSettings: helpers.fetchPublicSettings,
}) }))

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/api/client', () => ({
  default: {
    get: vi.fn(async () => ({
      data: ['gpt-5.4', 'gpt-5.5'].map((Name, j) => ({
        Name,
        Works: Array.from({ length: 10 }, (_, i) => ({
          ID: j * 10 + 10 - i,
          Created: '2026-12-29T10:00:00Z',
          Account: 'not-for-display',
          Reason: 'internal-only'
        }))
      }))
    }))
  }
}))

it('keeps the gallery in server order with no internal metadata or interactive controls', async () => {
  const wrapper = mount(QualityView, { global: { stubs: { QualityVideo: true, PlatformIcon: true } } })
  await flushPromises()
  expect(wrapper.findAll('h2').map((node) => node.text())).toEqual(['gpt-5.4', 'gpt-5.5'])
  expect(wrapper.findAll('article')).toHaveLength(20)
  expect(wrapper.findAll('time')).toHaveLength(20)
  expect(wrapper.findAll('quality-video-stub')[0].attributes('id')).toBe('10')
  expect(wrapper.findAll('button,iframe')).toHaveLength(0)
  expect(wrapper.text()).not.toMatch(/not-for-display|internal-only|精选|耗时/)
  wrapper.unmount()
})

it('removes previously displayed works and leaves the gallery when access is switched off', async () => {
  const wrapper = mount(QualityView, { global: { stubs: { QualityVideo: true, PlatformIcon: true } } })
  await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(20)
  vi.mocked(apiClient.get).mockRejectedValueOnce({ status: 404 })
  document.dispatchEvent(new Event('visibilitychange'))
  await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(0)
  expect(helpers.replace).toHaveBeenCalledWith('/dashboard')
  expect(helpers.fetchPublicSettings).toHaveBeenCalledWith(true)
  wrapper.unmount()
})
