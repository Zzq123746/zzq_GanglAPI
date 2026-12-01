import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SiteContentEditor from '../SiteContentEditor.vue'
const { importArchive } = vi.hoisted(() => ({ importArchive: vi.fn() }))
vi.mock('@/api/admin/siteContent', () => ({ importSiteArchive: importArchive }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('site content editor', () => {
  it('imports a Notion toggle FAQ with images into the normal question preview', async () => {
    const content = '# 常见问题\n\n- **如何查看使用情况？**\n\n    在控制台查看。\n\n- 如何继续？\n\n    查看截图。\n\n    ![截图](FAQ/image.png)'
    const url = '/api/v1/settings/site-content/images/' + 'c'.repeat(64) + '.png'
    importArchive.mockReset().mockResolvedValueOnce({ documents: [{ path: 'FAQ.md', content }] }).mockResolvedValueOnce({ content, images: { 'FAQ/image.png': url }, image_count: 1 })
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '## Existing\nAnswer', kind: 'faq' } })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['zip'], 'FAQ.zip')] })
    await input.trigger('change'); await flushPromises()
    expect(importArchive).toHaveBeenLastCalledWith(expect.any(File), 'faq', expect.objectContaining({ imageRefs: ['FAQ/image.png'] }))
    const draft = wrapper.emitted('update:modelValue')?.[0][0] as string
    expect(draft).toContain('## 如何继续？')
    await wrapper.setProps({ modelValue: draft })
    expect(wrapper.findAll('.content-editor-preview summary').map(node => node.text())).toEqual(['如何查看使用情况？', '如何继续？'])
    expect(wrapper.get('.content-editor-preview img').attributes('src')).toBe(url)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('imports a single-page ZIP and rewrites uploaded images before updating the draft', async () => {
    const content = '# API\n\n![Screenshot](Guide/image.png)'
    const url = '/api/v1/settings/site-content/images/' + 'b'.repeat(64) + '.png'
    importArchive.mockReset().mockResolvedValueOnce({ documents: [{ path: 'Guide.md', content }] }).mockResolvedValueOnce({ content, images: { 'Guide/image.png': url }, image_count: 1 })
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '# Old', kind: 'docs' } })
    const file = new File(['zip'], 'Notion.zip', { type: 'application/zip' })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change'); await flushPromises()
    expect(importArchive).toHaveBeenLastCalledWith(file, 'docs', expect.objectContaining({ document: 'Guide.md', imageRefs: ['Guide/image.png'] }))
    const draft = wrapper.emitted('update:modelValue')?.[0][0] as string
    expect(draft).toContain(url)
    await wrapper.setProps({ modelValue: draft })
    expect(wrapper.get('.content-editor-preview img').attributes('src')).toBe(url)
    expect(wrapper.find('.content-archive-picker').exists()).toBe(false)
    wrapper.unmount()
  })

  it('waits for page selection in a multi-page archive and preserves the draft if upload fails', async () => {
    importArchive.mockReset().mockResolvedValueOnce({ documents: [{ path: 'First.md', content: '# First' }, { path: 'Second.md', content: '# Second\n![x](missing.png)' }] }).mockRejectedValueOnce({ message: 'Missing image in ZIP' })
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '# Existing', kind: 'docs' } })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [new File(['zip'], 'Notion.zip')] })
    await input.trigger('change'); await flushPromises()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.get('select').setValue('Second.md')
    await wrapper.get('.content-archive-picker button').trigger('click'); await flushPromises()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.get('[role="alert"]').text()).toContain('Missing image in ZIP')
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('# Existing')
    wrapper.unmount()
  })

  it('explains how to import local images instead of silently leaving broken links', async () => {
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '# Existing', kind: 'docs' } })
    const file = new File(['md'], 'Guide.md')
    Object.defineProperty(file, 'text', { value: async () => '# Guide\n![x](local.png)' })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('siteContent.needsZip')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    wrapper.unmount()
  })

  it('imports a draft, previews it, and allows selecting the same file again', async () => {
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '', kind: 'docs' } })
    const file = new File(['# My API\n\n**Ready**'], 'api.md', { type: 'text/markdown' })
    Object.defineProperty(file, 'text', { value: async () => '# My API\n\n**Ready**' })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')
    await flushPromises()
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['# My API\n\n**Ready**'])
    await wrapper.setProps({ modelValue: '# My API\n\n**Ready**' })
    expect(wrapper.get('.content-editor-preview h1').text()).toBe('My API')
    expect((input.element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('.content-editor-save-hint').text()).toBe('siteContent.saveHint')
    wrapper.unmount()
  })

  it('does not replace the existing draft if a file is invalid', async () => {
    const wrapper = mount(SiteContentEditor, { props: { modelValue: '## Q\nOld answer', kind: 'faq' } })
    const file = new File(['invalid'], 'faq.md')
    Object.defineProperty(file, 'text', { value: async () => 'No headings' })
    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change')
    await flushPromises()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.get('[role="alert"]').text()).toBe('siteContent.invalidFaq')
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('## Q\nOld answer')
    wrapper.unmount()
  })
})
