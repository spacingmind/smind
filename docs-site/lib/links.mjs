import { BASE_PATH, SITE_URL } from './pages.mjs'

// Absolute links to the product site are intentional header/footer navigation.
// Root-relative links are always docs links and must carry the base path.
const PRODUCT_PATHS = new Set(['/', '/download', '/blog', '/services', '/contact', '/legal'])
const LEGACY_HOST = 'docs' + '.spacingmind.com'

export function internalLinkProblems(html, page = SITE_URL + '/') {
  const problems = []
  if (html.includes(LEGACY_HOST)) problems.push('legacy docs hostname')
  for (const match of html.matchAll(/\b(href|src|poster|action)\s*=\s*["']([^"']*)["']/gi)) {
    const [, attribute, raw] = match
    const value = raw.replace(/&amp;/g, '&').replace(/&#(?:x([0-9a-f]+)|(\d+));/gi, (_, hex, dec) => String.fromCodePoint(parseInt(hex ?? dec, hex ? 16 : 10)))
    if (!value || value.startsWith('#') || /^(?:mailto:|tel:|data:|blob:)/i.test(value)) continue
    let url
    try { url = new URL(value, page) } catch { problems.push(`invalid ${attribute}: ${value}`); continue }
    if (url.hostname === LEGACY_HOST) problems.push(`legacy ${attribute}: ${value}`)
    if (url.origin !== new URL(SITE_URL).origin) continue
    const productLink = attribute === 'href' && /^(?:https?:)?\/\//.test(value) && PRODUCT_PATHS.has(url.pathname)
    if (!productLink && !url.pathname.startsWith(BASE_PATH)) problems.push(`${attribute} escapes ${BASE_PATH}: ${value}`)
  }
  return problems
}
