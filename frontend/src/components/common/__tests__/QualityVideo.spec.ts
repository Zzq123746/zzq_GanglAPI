import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import QualityVideo from '../QualityVideo.vue'
import { qualityMedia } from '@/api/quality'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/quality', () => ({
  qualityMedia: vi.fn(async (_id: number, type: string) => 'blob:' + type)
}))
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})
describe('QualityVideo', () => {
  it('plays the MP4 even if the poster is missing and allows a rejected autoplay to be retried', async () => {
    vi.stubGlobal('IntersectionObserver', class {
      constructor(private fn: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() { this.fn([{ isIntersecting: true }]) }
      disconnect() {}
    })
    vi.stubGlobal('URL', { revokeObjectURL: vi.fn() })
    vi.mocked(qualityMedia).mockRejectedValueOnce(new Error('no thumbnail'))
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play')
      .mockRejectedValueOnce(new DOMException('blocked', 'NotAllowedError'))
      .mockResolvedValue(undefined)
    const wrapper = mount(QualityVideo, { props: { id: 293 } })
    await flushPromises()
    expect(wrapper.get('video').attributes('src')).toBe('blob:video')
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(play).toHaveBeenCalledTimes(2)
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
  })

  it('loads only visible works and pauses in the background without public controls', async () => {
    let show: (visible: boolean) => void = () => {}
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(fn: (entries: { isIntersecting: boolean }[]) => void) {
          show = (visible) => fn([{ isIntersecting: visible }])
        }
        observe() {}
        disconnect() {}
      }
    )
    let hidden = false
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
    const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue()
    const revoke = vi.fn()
    vi.stubGlobal('URL', { revokeObjectURL: revoke })
    const wrapper = mount(QualityVideo, { props: { id: 9 } })
    expect(qualityMedia).not.toHaveBeenCalled()
    show(true)
    await flushPromises()
    expect(qualityMedia).toHaveBeenCalledTimes(2)
    expect(wrapper.get('video').attributes('controls')).toBeUndefined()
    expect(wrapper.get('video').attributes('src')).toBe('blob:video')
    expect(play).toHaveBeenCalledTimes(1)
    show(false)
    expect(pause).toHaveBeenCalledTimes(1)
    show(true)
    hidden = true
    document.dispatchEvent(new Event('visibilitychange'))
    expect(pause).toHaveBeenCalledTimes(2)
    wrapper.unmount()
    expect(revoke).toHaveBeenCalledTimes(2)
  })
})
