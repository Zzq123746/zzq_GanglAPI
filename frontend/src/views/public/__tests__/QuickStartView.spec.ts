import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import QuickStartView from '../QuickStartView.vue'

const app = vi.hoisted(() => ({ siteName: 'GanglAPI', siteLogo: '', cachedPublicSettings: { api_docs_content: '', doc_url: 'https://external.example/docs' }, fetchPublicSettings: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useTheme', () => ({ useTheme: () => ({ isDark: false, toggleTheme: vi.fn() }) }))
const render = () => mount(QuickStartView, { global: { stubs: { RouterLink: RouterLinkStub, LocaleSwitcher: true, ApiRequestExample: true } } })

describe('on-site API document', () => {
  beforeEach(() => {
    app.cachedPublicSettings.api_docs_content = ''
    app.fetchPublicSettings.mockReset().mockImplementation(async () => app.cachedPublicSettings)
  })
  afterEach(() => {
    window.history.replaceState(null, '', window.location.pathname)
    vi.restoreAllMocks()
  })
  it('reads the saved document on-site instead of opening the external URL or default guide', async () => {
    app.cachedPublicSettings.api_docs_content = '# My API\n\n## Start\nUse **your key**.\n\n<script>bad()</script>'
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="imported-api-docs"] h1').text()).toBe('My API')
    expect(wrapper.find('.quickstart-steps').exists()).toBe(false)
    expect(wrapper.find('a[href="https://external.example/docs"]').exists()).toBe(false)
    expect(wrapper.find('script').exists()).toBe(false)
    wrapper.unmount()
  })
  it('shows the built-in guide when cleared and offers retry on a load failure', async () => {
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('.quickstart-steps').exists()).toBe(true)
    expect(wrapper.findAll('.quickstart-outline a')).toHaveLength(6)
    wrapper.unmount()
    app.fetchPublicSettings.mockRejectedValueOnce(new Error('network'))
    const failed = render()
    await flushPromises()
    expect(failed.get('[role="alert"]').text()).toContain('siteContent.loadFailed')
    expect(failed.find('.quickstart-sidebar').exists()).toBe(false)
    await failed.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(failed.find('.quickstart-steps').exists()).toBe(true)
    failed.unmount()
  })

  it('builds a nested outline from rendered headings with unique Chinese anchors and ignores code samples', async () => {
    app.cachedPublicSettings.api_docs_content = '# 使用文档\n\n## **开始**\n\n### 创建 `API Key`\n\n```md\n## 代码内的标题\n```\n\n## 开始\n\n## 开始-2\n\n![](image.png)'
    const wrapper = render()
    await flushPromises()
    const links = wrapper.findAll('.quickstart-outline a')
    expect(links.map(link => link.text())).toEqual(['开始', '创建 API Key', '开始', '开始-2'])
    const headings = wrapper.findAll('.quickstart-imported h2, .quickstart-imported h3')
    const anchors = headings.map(heading => heading.attributes('id'))
    expect(new Set(anchors).size).toBe(4)
    expect(links.map(link => decodeURIComponent(link.attributes('href')).slice(1))).toEqual(anchors)
    expect(links[1].attributes('style')).toContain('--outline-depth: 1')
    expect(wrapper.get('.quickstart-imported code').text()).toBe('API Key')
    expect(wrapper.get('.quickstart-imported img').attributes('src')).toBe('image.png')
    wrapper.unmount()
  })

  it.each([false, true])('navigates a chapter and closes the mobile outline (reduced motion = %s)', async reducedMotion => {
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      ...matchMedia(query), matches: query === '(prefers-reduced-motion: reduce)' ? reducedMotion : true,
    }))
    app.cachedPublicSettings.api_docs_content = '# 使用文档\n\n## 注册\n\n说明\n\n## 获取密钥\n\n说明'
    const wrapper = render()
    await flushPromises()
    const target = wrapper.findAll('.quickstart-imported h2')[1].element as HTMLElement
    const scrollIntoView = vi.fn()
    Object.defineProperty(target, 'scrollIntoView', { value: scrollIntoView })
    const focus = vi.spyOn(target, 'focus')
    await wrapper.get('.quickstart-outline-toggle').trigger('click')
    expect(wrapper.get('.quickstart-outline-toggle').attributes('aria-expanded')).toBe('true')
    await wrapper.findAll('.quickstart-outline a')[1].trigger('click')
    await flushPromises()
    expect(decodeURIComponent(window.location.hash)).toBe(`#${target.id}`)
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'start', behavior: reducedMotion ? 'instant' : 'smooth' })
    expect(focus).toHaveBeenCalledWith({ preventScroll: true })
    expect(wrapper.get('.quickstart-outline-toggle').attributes('aria-expanded')).toBe('false')
    wrapper.unmount()
  })

  it('does not show an empty sidebar for a document without headings', async () => {
    app.cachedPublicSettings.api_docs_content = 'API 使用说明。\n\n`# 这是一段代码`'
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('.quickstart-sidebar').exists()).toBe(false)
    expect(wrapper.get('[data-testid="imported-api-docs"]').text()).toContain('API 使用说明。')
    wrapper.unmount()
  })
})
