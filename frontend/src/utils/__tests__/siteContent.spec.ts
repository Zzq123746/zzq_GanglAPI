import { describe, expect, it } from 'vitest'
import { siteFAQFooter, prepareSiteImport, normalizeSiteFAQImport, parseSiteFAQs, readSiteContentFile, renderSiteMarkdown, siteContentError, SITE_CONTENT_LIMITS } from '../siteContent'

describe('imported site content', () => {
  it('preserves tables and code while removing scripts, event handlers and unsafe URLs', () => {
    const html = renderSiteMarkdown('# API\n\n| A | B |\n| - | - |\n| 1 | 2 |\n\n```js\nconst text = "<script>"\n```\n\n<script>alert(1)</script><img src="/logo.svg" onerror="alert(1)"><iframe src="https://example.com"></iframe>\n\n[bad](javascript:alert%281%29)\n\n[good](/keys)')
    expect(html).toContain('<table>')
    expect(html).toContain('&lt;script&gt;')
    expect(html).toContain('href="/keys"')
    expect(html).not.toMatch(/<script|onerror|<iframe|javascript:/)
  })

  it('separates questions by H2 and keeps headings in fenced code within their answer', () => {
    const items = parseSiteFAQs('# FAQ\n\nIntroduction\n\n## **How** & why?\nFirst answer\n\n```md\n## not a question\n```\n\n## Second question\n- Answer\n- More')
    expect(items).toHaveLength(2)
    expect(items[0].question).toBe('How & why?')
    expect(items[0].answer).toContain('## not a question')
    expect(items[1].answer).toContain('- More')
  })

  it('preserves inline code formatting in Markdown and Notion HTML questions', () => {
    const markdown = '## 使用 GanglAPI 时出现 `Reconnecting.. waiting for network` 是什么情况？\n\n请检查网络。'
    const [markdownFAQ] = parseSiteFAQs(markdown)
    expect(markdownFAQ.question).toBe('使用 GanglAPI 时出现 Reconnecting.. waiting for network 是什么情况？')
    expect(markdownFAQ.questionHtml).toContain('<code>Reconnecting.. waiting for network</code>')

    const html = '<article><details><summary>使用 GanglAPI 时出现 <code>Reconnecting.. waiting for network</code> 是什么情况？</summary><p>请检查网络。</p></details></article>'
    const [htmlFAQ] = parseSiteFAQs(html)
    expect(htmlFAQ.question).toBe(markdownFAQ.question)
    expect(htmlFAQ.questionHtml).toContain('<code>Reconnecting.. waiting for network</code>')
  })

  it('rejects missing answers, malformed FAQs, oversized UTF-8 and too many entries', () => {
    expect(siteContentError('Plain FAQ text', 'faq')).toBe('invalidFaq')
    expect(siteContentError('## Missing answer', 'faq')).toBe('invalidFaq')
    expect(siteContentError('中'.repeat(SITE_CONTENT_LIMITS.docs / 3 + 1), 'docs')).toBe('tooLarge')
    expect(siteContentError(Array.from({ length: 41 }, (_, i) => `## Q${i}\nAnswer`).join('\n\n'), 'faq')).toBe('tooManyFaqs')
    expect(siteContentError('', 'faq')).toBeNull()
    expect(siteContentError('## Q\nAnswer', 'faq')).toBeNull()
  })

  it('reads UTF-8 Markdown with a BOM and Windows newlines without changing code', async () => {
    const file = { name: 'guide.md', size: 30, text: async () => '\uFEFF# API\r\n\r\n`$API_KEY`' } as File
    expect(await readSiteContentFile(file, 'docs')).toBe('# API\n\n`$API_KEY`')
    await expect(readSiteContentFile({ ...file, name: 'guide.pdf' } as File, 'docs')).rejects.toThrow('invalidFile')
    await expect(readSiteContentFile({ ...file, size: SITE_CONTENT_LIMITS.docs + 1 } as File, 'docs')).rejects.toThrow('tooLarge')
    await expect(readSiteContentFile({ ...file, text: async () => '\ufffd\u0000' } as File, 'docs')).rejects.toThrow('invalidText')
  })

  it('reads Notion toggle lists with formatted questions, answer paragraphs, steps and images', () => {
    const content = '# 常见问题\n\n- **如何查看 Token 的使用情况？**\n\n    在控制台的 `使用记录` 中查看。\n\n- 如何继续原来的窗口？\n\n    请提供窗口链接。\n\n    1. 复制链接\n    2. 打开窗口\n\n    ![示例](常见问题/image.png)\n'
    const faqs = parseSiteFAQs(content)
    expect(faqs).toHaveLength(2)
    expect(faqs[0].question).toBe('如何查看 Token 的使用情况？')
    expect(faqs[0].answer).toContain('`使用记录`')
    const html = renderSiteMarkdown(faqs[1].answer)
    expect(html).toContain('<ol>')
    const answer = document.createElement('div')
    answer.innerHTML = html
    expect(decodeURIComponent(answer.querySelector('img')!.getAttribute('src')!)).toBe('常见问题/image.png')
    expect(siteContentError(content, 'faq')).toBeNull()
    const normalized = normalizeSiteFAQImport(content)
    expect(normalized).toContain('## <strong>如何查看 Token 的使用情况？</strong>')
    expect(parseSiteFAQs(normalized)).toEqual(faqs)
  })

  it('supports compact toggle exports without a blank line after the question and preserves code indentation', () => {
    const content = '- 问题一\n    回答一\n    - 第一步\n    - 第二步\n\n    ```js\n    function example() {\n      return "## Not a question"\n    }\n    ```\n- 问题二\n    回答二'
    const faqs = parseSiteFAQs(content)
    expect(faqs).toHaveLength(2)
    expect(faqs[0].answer).toContain('- 第一步')
    expect(faqs[0].answer).toContain('  return "## Not a question"')
    expect(faqs[1]).toEqual({ question: '问题二', answer: '回答二' })
  })

  it('accepts details/summary toggle exports and removes scripts while retaining images and links', () => {
    const content = '# FAQ\n\n<details><summary><strong>如何接入？</strong></summary><p>查看 <a href="/docs/quickstart">文档</a>。</p><img src="FAQ/image.png" onerror="bad()"><script>bad()</script></details>\n\n<details>\n<summary>响应速度如何？</summary>\n\n查看 **渠道状态**。\n\n</details>'
    const faqs = parseSiteFAQs(content)
    expect(faqs).toHaveLength(2)
    expect(faqs[0].question).toBe('如何接入？')
    expect(renderSiteMarkdown(faqs[0].answer)).toContain('href="/docs/quickstart"')
    expect(renderSiteMarkdown(faqs[0].answer)).toContain('src="FAQ/image.png"')
    expect(faqs[0].answer).not.toMatch(/onerror|<script/)
    expect(renderSiteMarkdown(faqs[1].answer)).toContain('<strong>渠道状态</strong>')
    expect(siteContentError(content, 'faq')).toBeNull()
    expect(normalizeSiteFAQImport(content)).toContain('## <strong>如何接入？</strong>')
  })

  it('does not confuse answer lists, nested details or code samples with additional questions', () => {
    const headings = '## 如何接入？\n\n- 步骤一\n- 步骤二\n\n```html\n<details><summary>示例</summary>回答</details>\n```'
    expect(parseSiteFAQs(headings)).toHaveLength(1)
    expect(normalizeSiteFAQImport(headings)).toBe(headings)
    expect(parseSiteFAQs('```html\n<details><summary>示例</summary>回答</details>\n```')).toEqual([])
    const nested = '<details><summary>问题</summary><p>回答</p><details><summary>补充</summary><p>细节</p></details></details>'
    expect(parseSiteFAQs(nested)).toHaveLength(1)
    expect(renderSiteMarkdown(parseSiteFAQs(nested)[0].answer)).toContain('细节')
  })

  it('validates empty toggles and the same maximum question count as heading FAQs', () => {
    expect(siteContentError('- 问题\n', 'faq')).toBe('invalidFaq')
    expect(siteContentError('<details><summary>问题</summary></details>', 'faq')).toBe('invalidFaq')
    expect(siteContentError('- [ ] To do', 'faq')).toBe('invalidFaq')
    expect(siteContentError(Array.from({ length: 41 }, (_, i) => `- Question ${i}\n\n    Answer`).join('\n\n'), 'faq')).toBe('tooManyFaqs')
  })

  it('preserves reference-style links and images in toggle answers and normalizes file imports', async () => {
    const content = '- 第一问\n\n    [文档][doc]\n\n    ![图片][pic]\n\n[doc]: /docs/quickstart\n[pic]: FAQ/image.png\n'
    const file = { name: 'FAQ.md', size: 120, text: async () => content } as File
    const normalized = await readSiteContentFile(file, 'faq')
    const container = document.createElement('div')
    container.innerHTML = renderSiteMarkdown(parseSiteFAQs(normalized)[0].answer)
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/docs/quickstart')
    expect(container.querySelector('img')?.getAttribute('src')).toBe('FAQ/image.png')
    expect(normalized.startsWith('## 第一问')).toBe(true)
  })
})

it('retains Notion text colors, the contact footer and images through HTML archive import', async () => {
  const { siteArchiveReferences, rewriteSiteArchiveImages } = await import('../siteContentArchive')
  const raw = '<html><head><style>.hidden{display:none}</style></head><body><article><details><summary>问题</summary><blockquote><strong><mark class="highlight-red hidden">重点</mark></strong></blockquote><img src="FAQ/a.png"></details><blockquote class="block-color-red">联系商家<br>QQ: 123</blockquote></article></body></html>'
  const source = prepareSiteImport(raw, 'FAQ.html', 'faq')
  expect(siteArchiveReferences(source).images).toEqual(['FAQ/a.png'])
  const saved = rewriteSiteArchiveImages(source, { 'FAQ/a.png': '/images/a.png' })
  const [faq] = parseSiteFAQs(saved)
  expect(faq.question).toBe('问题')
  expect(renderSiteMarkdown(faq.answer)).toContain('<mark class="highlight-red">重点</mark>')
  expect(renderSiteMarkdown(faq.answer)).toContain('src="/images/a.png"')
  expect(renderSiteMarkdown(siteFAQFooter(saved))).toContain('<blockquote class="highlight-red">联系商家<br>QQ: 123</blockquote>')
  expect(saved).not.toMatch(/hidden|<style/)
})
