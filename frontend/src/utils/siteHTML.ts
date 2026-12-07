import DOMPurify from 'dompurify'

const tags = [
  'article', 'header', 'div', 'span', 'mark', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'p', 'br', 'hr', 'ul', 'ol', 'li', 'blockquote', 'pre', 'code', 'strong', 'b',
  'em', 'i', 'u', 'del', 'a', 'img', 'figure', 'figcaption', 'details', 'summary',
  'table', 'thead', 'tbody', 'tr', 'th', 'td',
]
const colorClass = /^highlight-(gray|brown|orange|yellow|teal|green|blue|purple|pink|red)(?:_background)?$/

export function cleanSiteHTML(html: string): HTMLDivElement {
  const container = document.createElement('div')
  const fragment = DOMPurify.sanitize(html, {
    ALLOWED_TAGS: tags,
    ALLOWED_ATTR: ['href', 'src', 'alt', 'title', 'start', 'align', 'class', 'open'],
    ALLOW_DATA_ATTR: false,
    RETURN_DOM_FRAGMENT: true,
  })
  if (fragment) container.append(fragment)
  for (const element of container.querySelectorAll('[class]')) {
    const colors = [...element.classList]
      .map(name => name.replace(/^block-color-/, 'highlight-'))
      .filter(name => colorClass.test(name))
    if (colors.length) element.setAttribute('class', colors.join(' '))
    else element.removeAttribute('class')
  }
  return container
}

// Keep exported HTML out of the Markdown lexer, including blank lines in code
// examples. The same sanitizer runs again when displaying saved content.
export function wrapSiteHTML(inner: string): string {
  return '<article>' + inner + '</article>'
}

export function isSiteHTML(content: string): boolean {
  return content.trimStart().startsWith('<article>')
}

export function importSiteHTML(html: string): string {
  const clean = cleanSiteHTML(html)
  return wrapSiteHTML((clean.querySelector('article') || clean).innerHTML)
}
