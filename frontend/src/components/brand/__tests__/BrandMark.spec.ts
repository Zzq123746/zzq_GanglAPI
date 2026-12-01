import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import BrandMark from '../BrandMark.vue'

describe('site brand mark', () => {
  it.each([
    '', '/logo.svg', '/logo-home.svg', '/logo.svg?v=2', 'javascript:alert(1)',
    `${window.location.origin}/logo.svg`,
    `${window.location.origin}/logo-home.svg?v=2#mark`,
    `${window.location.origin}/brand-mark.svg`,
  ])('uses the new themed mark for the default or invalid source %s', src => {
    const wrapper = mount(BrandMark, { props: { src } })
    expect(wrapper.find('.brand-mark-default').exists()).toBe(true)
    expect(wrapper.find('img').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each(['https://example.com/logo.svg', '/uploads/logo.svg', 'data:image/png;base64,AA=='])('preserves a genuinely custom image %s', src => {
    const wrapper = mount(BrandMark, { props: { src } })
    expect(wrapper.get('img').attributes('src')).toBe(src)
    wrapper.unmount()
  })

  it('renders a configured logo and responds when settings switch back to the default', async () => {
    const wrapper = mount(BrandMark, { props: { src: 'https://example.com/custom.png' } })
    expect(wrapper.get('img').attributes('src')).toBe('https://example.com/custom.png')
    await wrapper.setProps({ src: '/logo.svg' })
    expect(wrapper.find('.brand-mark-default').exists()).toBe(true)
    wrapper.unmount()
  })
})
