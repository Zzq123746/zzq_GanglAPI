import { describe, expect, it } from 'vitest'
import { rewriteSiteArchiveImages, siteArchiveReferences } from '../siteContentArchive'
import { normalizeSiteFAQImport, parseSiteFAQs, renderSiteMarkdown } from '../siteContent'

const image = '/api/v1/settings/site-content/images/' + 'a'.repeat(64) + '.png'

describe('Notion Markdown images', () => {
  it('collects only local image references, including reference-style and HTML images', () => {
    const refs = siteArchiveReferences('![inline](Guide/picture%201.png)\n\n![ref][pic]\n\n[pic]: assets/ref.png\n\n<img src="assets/html.png" onerror="alert(1)">\n\n![remote](https://example.com/image.png)\n\n[page](Subpage.md)\n\n`![code](not-an-image.png)`\n\n```md\n![code](still-code.png)\n```')
    expect(refs.images).toEqual(['Guide/picture%201.png', 'assets/ref.png', 'assets/html.png'])
    expect(refs.externalImages).toBe(1)
    expect(refs.attachments).toBe(1)
  })

  it.each([
    '![Caption](assets/picture.png)',
    '![Caption](<assets/picture.png> "Title")',
    '![Caption][picture]\n\n[picture]: assets/picture.png',
    '- Intro\n- ![Caption](assets/picture.png)',
    '> An image\n>\n> ![Caption](assets/picture.png)',
    '1. First\n2. Nested:\n   - ![Caption](assets/picture.png)',
    '| Image | Description |\n| --- | --- |\n| ![Caption](assets/picture.png) | Sample |',
    '<img src="assets/picture.png" alt="Caption" onerror="alert(1)">',
  ])('rewrites images in Markdown without leaving a local file dependency: %s', markdown => {
    const output = rewriteSiteArchiveImages(markdown, { 'assets/picture.png': image })
    const container = document.createElement('div')
    container.innerHTML = renderSiteMarkdown(output)
    expect(container.querySelector('img')?.getAttribute('src')).toBe(image)
    expect(container.querySelector('img')?.getAttribute('onerror')).toBeNull()
    expect(siteArchiveReferences(output).images).toEqual([])
  })

  it('preserves fenced and inline code while converting a real image using the same filename', () => {
    const source = '# API\n\n`![x](assets/picture.png)`\n\n```md\n![x](assets/picture.png)\n```\n\n![x](assets/picture.png)\n'
    const output = rewriteSiteArchiveImages(source, { 'assets/picture.png': image })
    expect(output).toContain('`![x](assets/picture.png)`')
    expect(output).toContain('```md\n![x](assets/picture.png)\n```')
    expect(output).toContain(`![x](<${image}>)`)
    expect(output.startsWith('# API\n\n')).toBe(true)
  })

  it('does not rewrite external images or code when there is nothing to import', () => {
    const source = '# API\n\n![remote](https://example.com/a.png)\n\n```sh\ncurl "$BASE_URL"\n```\n'
    expect(rewriteSiteArchiveImages(source, {})).toBe(source)
  })

  it('keeps reference definitions for ordinary links when replacing reference images', () => {
    const source = '[Console][console]\n\n![Screenshot][pic]\n\n[console]: /dashboard\n[pic]: assets/picture.png\n'
    const output = rewriteSiteArchiveImages(source, { 'assets/picture.png': image })
    const container = document.createElement('div')
    container.innerHTML = renderSiteMarkdown(output)
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/dashboard')
    expect(container.querySelector('img')?.getAttribute('src')).toBe(image)
  })

  it.each([
    '# FAQ\n\n- **如何继续？**\n\n    参考这张截图。\n\n    ![截图](assets/picture.png)',
    '<details><summary>如何继续？</summary>\n![截图](assets/picture.png)\n</details>',
    '<details><summary>如何继续？</summary><p>参考截图。</p><img src="assets/picture.png"></details>',
  ])('keeps toggle questions and uploaded image URLs throughout import: %s', source => {
    const normalized = normalizeSiteFAQImport(source)
    expect(siteArchiveReferences(normalized).images).toEqual(['assets/picture.png'])
    const rewritten = rewriteSiteArchiveImages(normalized, { 'assets/picture.png': image })
    const faqs = parseSiteFAQs(rewritten)
    expect(faqs).toHaveLength(1)
    expect(faqs[0].question).toBe('如何继续？')
    const container = document.createElement('div')
    container.innerHTML = renderSiteMarkdown(faqs[0].answer)
    expect(container.querySelector('img')?.getAttribute('src')).toBe(image)
  })
})
