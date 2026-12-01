import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import FAQView from '../FAQView.vue'

const app = vi.hoisted(() => ({ siteName: 'GanglAPI', siteLogo: '', cachedPublicSettings: { faq_content: '' }, fetchPublicSettings: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: true, toggleTheme: vi.fn() }) }))
enableAutoUnmount(afterEach)
const render = () => mount(FAQView, { global: { stubs: { RouterLink: RouterLinkStub, LocaleSwitcher: true } } })
beforeEach(() => {
  app.cachedPublicSettings.faq_content = ''
  app.fetchPublicSettings.mockReset().mockImplementation(async () => app.cachedPublicSettings)
})

describe('full on-site FAQ', () => {
  it('shows all saved questions with safe rich text and images and supports search', async () => {
    app.cachedPublicSettings.faq_content = Array.from({ length: 5 }, (_, i) => `## Question ${i + 1}\n\nAnswer ${i + 1}`).join('\n\n') + '\n\n**Key instructions**\n\n![Guide](/api/v1/site-content/images/example.png)\n\n<script>bad()</script>'
    const wrapper = render()
    await flushPromises()
    expect(app.fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(wrapper.findAll('details')).toHaveLength(5)
    expect(wrapper.get('.faq-answer img').attributes('src')).toBe('/api/v1/site-content/images/example.png')
    expect(wrapper.find('script').exists()).toBe(false)
    expect(wrapper.get('.faq-feedback').text()).toBe('siteContent.faqFeedback')
    expect(wrapper.get('.faq-list').element.compareDocumentPosition(wrapper.get('.faq-feedback').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await wrapper.get('input[type="search"]').setValue('instructions')
    expect(wrapper.findAll('details')).toHaveLength(1)
    expect(wrapper.get('summary').text()).toBe('Question 5')
    await wrapper.get('input[type="search"]').setValue('missing')
    expect(wrapper.text()).toContain('experience.faqNoResults')
    await wrapper.get('.faq-state button').trigger('click')
    expect(wrapper.findAll('details')).toHaveLength(5)
    expect(wrapper.getComponent('.faq-back').props('to')).toBe('/home#faq')
  })

  it('shares the default questions with the homepage when nothing is configured', async () => {
    const wrapper = render()
    await flushPromises()
    expect(wrapper.findAll('summary').map(item => item.text())).toEqual(['experience.faqOne', 'experience.faqTwo', 'experience.faqThree'])
  })

  it('retries a failed load and displays the latest saved content', async () => {
    app.fetchPublicSettings.mockRejectedValueOnce(new Error('offline'))
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('siteContent.loadFailed')
    app.cachedPublicSettings.faq_content = '## Updated question\n\nUpdated answer'
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.get('summary').text()).toBe('Updated question')
  })
})
