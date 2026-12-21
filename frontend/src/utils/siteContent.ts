import { cleanSiteHTML, importSiteHTML, isSiteHTML, wrapSiteHTML } from './siteHTML'
import DOMPurify from 'dompurify'
import { marked, type Tokens, type TokensList } from 'marked'

export type SiteContentKind = 'docs' | 'faq'
export const SITE_CONTENT_LIMITS = { docs: 256 * 1024, faq: 64 * 1024 } as const
export const MAX_SITE_FAQS = 40

export interface SiteFAQ { question: string; answer: string; questionHtml?: string }

export const HOME_FAQ_LIMIT = 3

/** The landing preview and full FAQ page share the same saved questions. */
export function resolveSiteFAQs(content: string, translate: (key: string) => string): SiteFAQ[] {
  if (content.trim() && !siteContentError(content, 'faq')) return parseSiteFAQs(content)
  return ['One', 'Two', 'Three'].map(key => ({
    question: translate(`experience.faq${key}`),
    answer: translate(`experience.faq${key}Answer`),
  }))
}

export function renderSiteMarkdown(content: string): string {
  const container = cleanSiteHTML(isSiteHTML(content) ? content : marked.parse(content, { async: false, gfm: true }))
  for (const table of container.querySelectorAll('table')) {
    const scroller = document.createElement('div')
    scroller.className = 'site-table-scroll'
    table.replaceWith(scroller)
    scroller.append(table)
  }
  return container.innerHTML
}

/** Keep inline formatting in FAQ questions while retaining plain text for search and validation. */
function cleanQuestionHTML(html: string): string {
  const container = cleanSiteHTML(`<span>${html}</span>`)
  return container.querySelector('span')?.innerHTML || ''
}

function questionMarkup(source: string): string {
  return cleanQuestionHTML(marked.parseInline(source, { async: false }))
}

function questionTextFromHTML(html: string): string {
  const container = document.createElement('div')
  container.innerHTML = html
  return container.textContent?.trim() || ''
}

function hasQuestionFormatting(html: string): boolean {
  return /<(?:code|strong|b|em|i|u|del|mark|a|br)\b/i.test(html)
}

function createQuestion(questionHtml: string): Pick<SiteFAQ, 'question' | 'questionHtml'> {
  const question = questionTextFromHTML(questionHtml)
  return hasQuestionFormatting(questionHtml) ? { question, questionHtml } : { question }
}

/** Notion toggle FAQs can end with a separate contact note after the last question. */
export function siteFAQFooter(content: string): string {
  if (!isSiteHTML(content)) return ''
  const container = cleanSiteHTML(content)
  const lastToggle = [...container.querySelectorAll('details')].filter(node => !node.parentElement?.closest('details')).pop()
  if (!lastToggle) return ''
  const range = document.createRange()
  range.selectNodeContents(container)
  range.setStartAfter(lastToggle)
  const footer = document.createElement('div')
  footer.append(range.cloneContents())
  return footer.textContent?.trim() || footer.querySelector('img') ? wrapSiteHTML(footer.innerHTML) : ''
}

function withReferences(answer: string, tokens: TokensList): string {
  if (!answer.trim()) return ''
  const definitions = Object.entries(tokens.links).map(([key, link]) => {
    const title = link.title ? ` "${link.title.replace(/([\\"])/g, '\\$1')}"` : ''
    return `[${key}]: <${link.href}>${title}`
  })
  return [answer.trim(), ...definitions].join('\n\n')
}

/** Notion toggle lists export as list items with indented answers, or as
 * details/summary HTML. Keep those formats distinct from lists inside H2 answers.
 * Parsing code examples as questions is deliberately avoided.
 */
export function parseSiteFAQs(content: string): SiteFAQ[] {
  if (isSiteHTML(content)) {
    const container = cleanSiteHTML(content)
    const toggles = [...container.querySelectorAll('details')].filter(node => !node.parentElement?.closest('details'))
    if (toggles.length) return toggles.map(toggle => {
      const summary = toggle.querySelector(':scope > summary')
      const question = createQuestion(cleanQuestionHTML(summary?.innerHTML || ''))
      summary?.remove()
      const answer = toggle.innerHTML.trim()
      return { ...question, answer: answer ? wrapSiteHTML(answer) : '' }
    })
    const headings = [...container.querySelectorAll('h2')]
    return headings.map((heading, index) => {
      const range = document.createRange()
      range.selectNodeContents(container)
      range.setStartAfter(heading)
      if (headings[index + 1]) range.setEndBefore(headings[index + 1])
      const answer = document.createElement('div')
      answer.append(range.cloneContents())
      const question = createQuestion(cleanQuestionHTML(heading.innerHTML))
      return { ...question, answer: answer.textContent?.trim() || answer.querySelector('img') ? wrapSiteHTML(answer.innerHTML) : '' }
    })
  }
  const tokens = marked.lexer(content)
  const hasHeadings = tokens.some(token => token.type === 'heading' && token.depth === 2)
  if (!hasHeadings) {
    const container = document.createElement('div')
    container.innerHTML = DOMPurify.sanitize(marked.parse(content, { async: false, gfm: true }), { ADD_TAGS: ['details', 'summary'] })
    const toggles = [...container.querySelectorAll('details')].filter(toggle => !toggle.parentElement?.closest('details'))
    if (toggles.length) {
      return toggles.map(toggle => {
        const summary = [...toggle.children].find(child => child.tagName === 'SUMMARY')
        const question = createQuestion(questionMarkup(summary?.innerHTML || ''))
        summary?.remove()
        return { ...question, answer: withReferences(toggle.innerHTML, tokens) }
      })
    }
    const items = tokens.filter(token => token.type === 'list').flatMap(token => (token as Tokens.List).items)
    if (items.length) {
      return items.map(item => {
        const [firstLine, ...answerLines] = item.text.split('\n')
        const nonempty = answerLines.filter(line => line.trim())
        // Marked already removes the bullet indent. Remove only the common
        // remaining indent so nested lists and fenced code retain their structure.
        const indent = nonempty.length ? Math.min(...nonempty.map(line => line.match(/^ */)![0].length)) : 0
        const question = item.task ? { question: '' } : createQuestion(questionMarkup(firstLine.replace(/^#{1,6}\s+/, '')))
        return {
          ...question,
          answer: withReferences(answerLines.map(line => line.slice(Math.min(indent, line.match(/^ */)![0].length))).join('\n'), tokens),
        }
      })
    }
  }
  const result: SiteFAQ[] = []
  let current: SiteFAQ | undefined
  for (const token of tokens) {
    if (token.type === 'heading' && token.depth === 2) {
      if (current) result.push(current)
      current = { ...createQuestion(questionMarkup(token.text)), answer: '' }
    } else if (current) {
      current.answer += token.raw
    }
  }
  if (current) result.push(current)
  return result.map(item => ({ ...item, answer: withReferences(item.answer, tokens) }))
}

/** Normalize imported toggles before image discovery/replacement. Existing H2
 * documents stay unchanged; imported questions remain editable in Markdown.
 */
export function normalizeSiteFAQImport(content: string): string {
  if (marked.lexer(content).some(token => token.type === 'heading' && token.depth === 2)) return content
  const faqs = parseSiteFAQs(content)
  if (!faqs.length || faqs.some(item => !item.question || !item.answer)) return content
  return faqs.map(item => {
    const question = item.questionHtml || item.question.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/([\\`*_\[\]])/g, '\\$1').replace(/\s*\n\s*/g, ' ')
    return `## ${question}\n\n${item.answer}`
  }).join('\n\n') + '\n'
}

export function siteContentError(content: string, kind: SiteContentKind): string | null {
  if (new TextEncoder().encode(content).byteLength > SITE_CONTENT_LIMITS[kind]) return 'tooLarge'
  if (content.includes('\u0000') || content.includes('\ufffd')) return 'invalidText'
  if (kind === 'faq' && content.trim()) {
    const faqs = parseSiteFAQs(content)
    if (!faqs.length || faqs.some(item => !item.question || !item.answer)) return 'invalidFaq'
    if (faqs.length > MAX_SITE_FAQS) return 'tooManyFaqs'
  }
  return null
}

export function prepareSiteImport(raw: string, name: string, kind: SiteContentKind): string {
  if (/\.html?$/i.test(name)) return importSiteHTML(raw)
  return kind === 'faq' ? normalizeSiteFAQImport(raw) : raw
}

export async function readSiteContentFile(file: File, kind: SiteContentKind): Promise<string> {
  if (!/\.(md|markdown|txt|html?)$/i.test(file.name)) throw new Error('invalidFile')
  if (file.size > SITE_CONTENT_LIMITS[kind]) throw new Error('tooLarge')
  const raw = (await file.text()).replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n')
  const content = prepareSiteImport(raw, file.name, kind)
  const error = siteContentError(content, kind)
  if (error) throw new Error(error)
  return content
}
