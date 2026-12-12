// Fixture-only frames for #1479. No daemon connection, prompts or provider runs.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.argv[2]
if (!out) throw new Error('Pass an evidence directory')
await fs.mkdir(out, { recursive: true })
console.log(`Frame harness PID ${process.pid}`)

const entry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { RunErrorBox } from '@/components/timeline/run-error-box';
import '@/index.css';
document.documentElement.classList.toggle('dark', new URLSearchParams(location.search).get('theme') === 'dark');
const h = React.createElement;
const timeout = 'cancelled: permission "git ls-tree origin/develop plugin-examples/" timed out after 5m0s';
const abandoned = 'cancelled: permission "git ls-tree origin/develop plugin-examples/" was abandoned by the provider';
const run = (id, err, extra = {}) => ({ id, provider: 'fixture', prompt: '', status: 'done', startedAt: '2026-12-11T00:00:00Z', items: [], err, ...extra });
createRoot(document.getElementById('root')).render(
  h('main', { className: 'mx-auto flex min-h-dvh w-full max-w-3xl flex-col gap-6 bg-background p-6 text-foreground', 'data-frame-ready': true },
    h('h1', { className: 'text-ui-lg font-semibold' }, 'Permission requests'),
    h('section', { className: 'flex flex-col gap-2' },
      h('h2', { className: 'text-ui-sm font-medium' }, 'Permission timeout'),
      h(RunErrorBox, { run: run('timeout', timeout) })),
    h('section', { className: 'flex flex-col gap-2' },
      h('h2', { className: 'text-ui-sm font-medium' }, 'Provider stopped while waiting'),
      h(RunErrorBox, { run: run('abandoned', abandoned, { status: 'error', failureKind: 'cli_exited' }) })))
);
`
const moduleID = '\0permission-friction-1479'
const html = '<!doctype html><html lang="en"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1"><style>@layer reset, theme, base, astryx-base, astryx-theme, components, utilities;</style><title>Permission frames</title></head><body><div id="root"></div><script type="module">import "virtual:permission-friction-1479"</script></body></html>'
const fixture = {
  name: 'permission-friction-frames',
  resolveId(id) { if (id === 'virtual:permission-friction-1479') return moduleID },
  load(id) { if (id === moduleID) return entry },
  configureServer(server) {
    server.middlewares.use('/permission-friction-1479.html', async (_req, res, next) => {
      try {
        res.setHeader('Content-Type', 'text/html')
        res.end(await server.transformIndexHtml('/permission-friction-1479.html', html))
      } catch (error) { next(error) }
    })
  },
}
const server = await createServer({
  root, configFile: path.join(root, 'vite.config.ts'), plugins: [fixture],
  server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false },
})
let browser
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const macChrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  const installedChrome = process.platform === 'darwin' ? await fs.access(macChrome).then(() => macChrome, () => undefined) : undefined
  browser = await chromium.launch({ executablePath: process.argv[3] ?? process.env.PW_CHROMIUM_PATH ?? installedChrome })
  for (const width of [1280, 390]) for (const theme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width, height: 900 }, colorScheme: theme })
    const page = await context.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.routeWebSocket('**/*', route => {
      if (new URL(route.url()).pathname === '/ws') errors.push('Fixture attempted a daemon connection')
      route.close()
    })
    await page.goto(`${server.resolvedUrls.local[0]}permission-friction-1479.html?theme=${theme}`)
    await page.locator('[data-frame-ready]').waitFor()
    await page.getByTestId('run-error').filter({ hasText: 'was abandoned by the provider' }).waitFor()
    await page.evaluate(() => document.fonts.ready)
    if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error('Horizontal overflow')
    await page.screenshot({ path: path.join(out, `permission-${width}-${theme}.png`), fullPage: true, animations: 'disabled' })
    await context.close()
    if (errors.length) throw new Error(errors.join('\n'))
  }
  console.log(`4 frames captured in ${out}; no prompts or daemon connections`)
} finally {
  await browser?.close()
  await server.close()
}
