import { marked, type Token, type Tokens } from 'marked'
import { cleanSiteHTML, isSiteHTML } from './siteHTML'
import DOMPurify from 'dompurify'

export const MAX_SITE_ARCHIVE_BYTES = 20 * 1024 * 1024

export interface SiteArchiveReferences { images: string[]; externalImages: number; attachments: number }

function localReference(value: string): boolean {
  return !!value && !/^(?:[a-z][a-z\d+.-]*:|\/|#)/i.test(value)
}

function htmlImages(raw: string): HTMLDivElement {
  const container = document.createElement('div')
  // Raw HTML is never executed by inspection/import. Preview uses the same
  // sanitizer as the public document renderer.
  container.innerHTML = DOMPurify.sanitize(raw)
  return container
}

export function siteArchiveReferences(content: string): SiteArchiveReferences {
  const images = new Set<string>()
  const external = new Set<string>()
  let attachments = 0
  const image = (value: string) => { if (localReference(value)) images.add(value); else if (/^https?:\/\//i.test(value)) external.add(value) }
  if (isSiteHTML(content)) {
    const container = cleanSiteHTML(content)
    container.querySelectorAll('img[src]').forEach(img => image(img.getAttribute('src') || ''))
    attachments = [...container.querySelectorAll('a[href]')].filter(link => localReference(link.getAttribute('href') || '') && !link.querySelector('img')).length
    return { images: [...images], externalImages: external.size, attachments }
  }
  marked.walkTokens(marked.lexer(content), token => {
    if (token.type === 'image') image(token.href)
    if (token.type === 'link' && localReference(token.href)) attachments++
    if (token.type === 'html') {
      const container = htmlImages(token.raw)
      container.querySelectorAll('img[src]').forEach(img => image(img.getAttribute('src') || ''))
      container.querySelectorAll('a[href]').forEach(link => { if (localReference(link.getAttribute('href') || '')) attachments++ })
    }
  })
  return { images: [...images], externalImages: external.size, attachments }
}

/** Rewrite image destinations while preserving editable Markdown and code blocks.
 * Nested lists/quotes containing images are normalized to equivalent Markdown.
 * No global text replacement: a filename mentioned inside code stays literal.
 */
export function rewriteSiteArchiveImages(content: string, images: Record<string, string>): string {
  if (isSiteHTML(content)) {
    const container = cleanSiteHTML(content)
    for (const img of container.querySelectorAll('img[src]')) {
      const src = img.getAttribute('src') || ''
      if (!Object.prototype.hasOwnProperty.call(images, src)) continue
      img.setAttribute('src', images[src])
      const link = img.closest('a')
      if (link?.getAttribute('href') === src) link.setAttribute('href', images[src])
    }
    return container.innerHTML
  }
  const tokens = marked.lexer(content)
  const replacements = new Map<Token, string>()
  marked.walkTokens(tokens, token => {
    if (token.type === 'image' && images[token.href]) {
      const alt = token.text.replace(/([\\[\]])/g, '\\$1').replace(/\n/g, ' ')
      const title = token.title ? ` "${token.title.replace(/([\\"])/g, '\\$1')}"` : ''
      replacements.set(token, `![${alt}](<${images[token.href]}>${title})`)
    } else if (token.type === 'html') {
      const container = htmlImages(token.raw)
      let changed = false
      container.querySelectorAll('img[src]').forEach(img => {
        const replacement = images[img.getAttribute('src') || '']
        if (replacement) { img.setAttribute('src', replacement); changed = true }
      })
      if (changed) replacements.set(token, container.innerHTML)
    }
  })
  const rewriteChildren = (raw: string, children: Token[]): string => {
    let cursor = 0
    let result = ''
    for (const child of children) {
      const rewritten = rewrite(child)
      const position = raw.indexOf(child.raw, cursor)
      if (position < 0) {
        if (rewritten !== child.raw) throw new Error('rewriteFailed')
        continue
      }
      result += raw.slice(cursor, position) + rewritten
      cursor = position + child.raw.length
    }
    return result + raw.slice(cursor)
  }
  const rewrite = (token: Token): string => {
    if (replacements.has(token)) return replacements.get(token)!
    if (token.type === 'code' || token.type === 'codespan') return token.raw
    if (token.type === 'blockquote') {
      const quote = token as Tokens.Blockquote
      const body = quote.tokens.map(rewrite).join('')
      if (body === quote.tokens.map(child => child.raw).join('')) return token.raw
      return body.trimEnd().split('\n').map(line => `> ${line}`).join('\n') + '\n\n'
    }
    if (token.type === 'list') {
      const list = token as Tokens.List
      const items = list.items.map(item => ({ item, body: item.tokens.map(rewrite).join('') }))
      if (items.every(({ item, body }) => body === item.tokens.map(child => child.raw).join(''))) return token.raw
      return items.map(({ item, body }, index) => {
        const marker = list.ordered ? `${Number(list.start) + index}. ` : '- '
        const task = item.task ? `[${item.checked ? 'x' : ' '}] ` : ''
        return marker + task + body.trimEnd().split('\n').join('\n' + ' '.repeat(marker.length))
      }).join('\n\n') + '\n\n'
    }
    if (token.type === 'table') {
      const table = token as Tokens.Table
      const cells: Tokens.TableCell[] = [...table.header, ...table.rows.flat()]
      let cursor = 0
      let result = ''
      for (const cell of cells) {
        const rewritten = rewriteChildren(cell.text, cell.tokens)
        const position = token.raw.indexOf(cell.text, cursor)
        if (position < 0) { if (rewritten !== cell.text) throw new Error('rewriteFailed'); continue }
        result += token.raw.slice(cursor, position) + rewritten
        cursor = position + cell.text.length
      }
      return result + token.raw.slice(cursor)
    }
    if ('tokens' in token && Array.isArray(token.tokens)) return rewriteChildren(token.raw, token.tokens)
    return token.raw
  }
  const rewritten = rewriteChildren(content, tokens)
  // A format we cannot rewrite safely must not silently publish broken images.
  if (siteArchiveReferences(rewritten).images.some(ref => images[ref])) throw new Error('rewriteFailed')
  return rewritten
}
