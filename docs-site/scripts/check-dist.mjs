// Post-build check: VitePress logs an SSR error and still writes an empty page,
// so assert every page really has its content. Usage: node scripts/check-dist.mjs [dist]
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { internalLinkProblems } from '../lib/links.mjs'
import { inlineScriptHashes } from '../lib/headers.mjs'
import { OG_IMAGE_HEIGHT, OG_IMAGE_URL, OG_IMAGE_WIDTH, SITE_URL, SITE_NAME, pageTitle, pageUrl, readPages } from '../lib/pages.mjs'

const root = path.resolve(process.argv[2] ?? path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '.vitepress', 'dist'))
const dist = path.join(root, 'docs')
const problems = []
const need = (ok, msg) => ok || problems.push(msg)

function listHtmlFiles(dir, rel = '') {
  const out = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const nextRel = rel ? `${rel}/${entry.name}` : entry.name
    if (entry.isDirectory()) out.push(...listHtmlFiles(path.join(dir, entry.name), nextRel))
    else if (entry.isFile() && entry.name.endsWith('.html')) out.push(nextRel)
  }
  return out
}
const allHtmlFiles = listHtmlFiles(dist)

for (const p of readPages()) {
  const html = fs.readFileSync(path.join(dist, p.slug === 'index' ? 'index.html' : `${p.slug}.html`), 'utf8')
  const w = p.slug
  need((html.match(/<h1[ >]/g) ?? []).length === 1, `${w}: want exactly one <h1>`)
  need(html.includes(`<title>${pageTitle(p)}</title>`), `${w}: <title>`)
  need(html.includes(`rel="canonical" href="${pageUrl(w)}"`), `${w}: canonical`)
  need(html.includes('name="description"'), `${w}: meta description`)
  need(html.includes(`property="og:image" content="${OG_IMAGE_URL}"`), `${w}: og:image`)
  need(html.includes(`name="twitter:image" content="${OG_IMAGE_URL}"`), `${w}: twitter:image`)
  need(
    html.includes(`property="og:image:width" content="${OG_IMAGE_WIDTH}"`) && html.includes(`property="og:image:height" content="${OG_IMAGE_HEIGHT}"`),
    `${w}: og:image dimensions`,
  )
  need(html.includes('name="twitter:card" content="summary_large_image"'), `${w}: twitter:card summary_large_image`)
  need(html.includes(`"image":"${OG_IMAGE_URL}"`), `${w}: JSON-LD image`)
  need(html.includes('property="og:title"') && html.includes('name="twitter:card"'), `${w}: og/twitter`)
  need(html.includes('class="page-summary"'), `${w}: summary paragraph`)
  need(html.includes('"@type":"TechArticle"') && html.includes('"@type":"BreadcrumbList"'), `${w}: JSON-LD`)
  need(html.includes('"@context":"https://schema.org","@type":"SoftwareApplication"') === (w === 'index'), `${w}: SoftwareApplication only on home`)
  need(/<main[\s\S]*<p/.test(html) && html.length > 12000, `${w}: body missing (SSR error?)`)
  need(
    /<a class="title"[^>]*href="https:\/\/www\.spacingmind\.com"[^>]*target="_self"/.test(html),
    `${w}: header logo must use target="_self" so VitePress router does not trap same-origin home navigation`,
  )
  need(
    /href="https:\/\/www\.spacingmind\.com"[^>]*target="_self"[^>]*class="lp-logo"|class="lp-logo"[^>]*href="https:\/\/www\.spacingmind\.com"[^>]*target="_self"/.test(html),
    `${w}: footer logo must use target="_self"`,
  )
  need(
    /href="https:\/\/www\.spacingmind\.com\/download"[^>]*target="_self"/.test(html),
    `${w}: download button must use target="_self"`,
  )
  need(!html.includes('&lt;!--'), `${w}: HTML comment shown as text`)
  need(fs.existsSync(path.join(dist, `${w}.md`)), `${w}: raw .md copy`)
}
for (const f of ['llms.txt', 'llms-full.txt', 'sitemap.xml', '404.html']) need(fs.existsSync(path.join(dist, f)), `missing ${f}`)
need(fs.existsSync(path.join(dist, 'og-card.png')), 'missing og-card.png')
// The site is served by a Cloudflare Worker (docs-site/wrangler.docs.jsonc), not GitHub Pages: no Pages leftovers.
for (const f of ['CNAME', '.nojekyll']) need(!fs.existsSync(path.join(dist, f)), `${f} is a GitHub Pages file and must not be built`)
// Security headers: the CSP must list the hash of every executable inline script of every built page, and stay strict.
need(fs.existsSync(path.join(root, '_headers')), 'missing asset-root _headers')
need(!fs.existsSync(path.join(root, 'robots.txt')) && !fs.existsSync(path.join(dist, 'robots.txt')), 'robots.txt belongs to the landing site')
need(fs.readdirSync(root).every((f) => ['docs', '_headers'].includes(f)), 'public files escaped the docs subtree')
if (fs.existsSync(path.join(root, '_headers'))) {
  const headers = fs.readFileSync(path.join(root, '_headers'), 'utf8')
  need(headers.includes('/docs/assets/*'), '_headers: asset cache path must include /docs/')
  for (const h of ['X-Content-Type-Options: nosniff', 'Referrer-Policy: strict-origin-when-cross-origin', 'X-Frame-Options: DENY', 'Permissions-Policy:', 'frame-ancestors \'none\'', 'Cache-Control: public, max-age=31536000, immutable']) {
    need(headers.includes(h), `_headers: missing ${h}`)
  }
  const scriptSrc = /script-src ([^;\n]*)/.exec(headers)?.[1] ?? ''
  need(!/'unsafe-eval'|'unsafe-inline'/.test(scriptSrc), "_headers: script-src must not allow 'unsafe-eval' or 'unsafe-inline'")
  need(headers.includes("connect-src 'self' https://search-for-agents.spacingmind.com"), "_headers: connect-src must include the AI search origin")
  for (const f of allHtmlFiles) {
    for (const hash of inlineScriptHashes(fs.readFileSync(path.join(dist, f), 'utf8'))) need(scriptSrc.includes(hash), `${f}: an inline script is not in the CSP (${hash})`)
  }
}
const sitemap = fs.readFileSync(path.join(dist, 'sitemap.xml'), 'utf8')
for (const p of readPages()) need(sitemap.includes(`<loc>${pageUrl(p.slug)}</loc>`), `${p.slug}: sitemap URL`)
for (const loc of sitemap.matchAll(/<loc>(.*?)<\/loc>/g)) need(loc[1].startsWith(SITE_URL + '/'), `sitemap escapes docs: ${loc[1]}`)
for (const file of allHtmlFiles) {
  const html = fs.readFileSync(path.join(dist, file), 'utf8')
  problems.push(...internalLinkProblems(html, pageUrl(file.replace(/\.html$/, ''))).map((p) => `${file}: ${p}`))
  for (const attr of html.matchAll(/(?:href|src)="(\/docs\/[^"?#]*)/g)) {
    const relative = decodeURI(attr[1].slice('/docs/'.length))
    const candidates = [relative, relative + '.html', path.join(relative, 'index.html')]
    need(candidates.some((p) => fs.existsSync(path.join(dist, p))), `${file}: missing local target ${attr[1]}`)
  }
}
for (const p of readPages()) {
  const html = fs.readFileSync(path.join(dist, `${p.slug}.html`), 'utf8')
  need(html.includes(`property="og:url" content="${pageUrl(p.slug)}"`), `${p.slug}: og:url`)
  need(html.includes(`rel="alternate" type="text/markdown" href="${SITE_URL}/${p.slug}.md"`), `${p.slug}: Markdown alternate`)
  const graphs = [...html.matchAll(/<script type="application\/ld\+json">(.*?)<\/script>/g)].map((m) => JSON.parse(m[1]))
  for (const graph of graphs.filter((g) => ['TechArticle', 'SoftwareApplication'].includes(g['@type']))) need(graph.url === pageUrl(p.slug), `${p.slug}: JSON-LD url`)
}
for (const p of readPages()) need(fs.readFileSync(path.join(dist, 'llms.txt'), 'utf8').includes(`${SITE_URL}/${p.slug}.md`), `${p.slug}: llms URL`)
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
console.log('docs-site dist ok')
