// Fixture-only browser frames. No daemon, provider process, credentials or prompts.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.env.PLUGIN_FRAMES_OUT
if (!out) throw new Error('Set PLUGIN_FRAMES_OUT to an evidence directory')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_PATH || undefined })
  for (const width of [1280, 390]) for (const theme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width, height: 1000 }, colorScheme: theme })
    const page = await context.newPage()
    page.setDefaultTimeout(60000)
    const errors = []
    page.on('pageerror', (error) => errors.push(error.message))
    // Fixture must never make a websocket connection to any daemon.
    await page.routeWebSocket('**/*', (route) => {
      if (new URL(route.url()).pathname === '/ws') errors.push('Fixture attempted a daemon connection')
      route.close() // Also refuse Vite's optional HMR socket; never forward a socket.
    })
    for (const view of ['detail', 'list', 'picker']) for (const state of ['active', 'unset', 'disabled', 'global_off', ...(view === 'picker' ? ['removed'] : [])]) {
      console.log(`Capturing ${view} ${state} ${width} ${theme}`)
      await page.goto(`${url}plugin-provider-frames.html?view=${view}&state=${state}`)
      await page.locator('[data-frame-ready]').waitFor()
      if (view === 'picker') {
        await page.getByTestId('composer-model-picker').click()
        await page.getByTestId('model-search-input').waitFor()
      } else if (view === 'detail') await page.getByText('Plugin ACP provider', { exact: !['disabled', 'global_off'].includes(state) }).waitFor()
      else await page.getByRole('button', { name: /from plugin acme/ }).waitFor()
      await page.evaluate(() => document.fonts.ready)
      await page.screenshot({ path: path.join(out, `${view}-${state}-${width}-${theme}.png`), fullPage: true, animations: 'disabled' })
      if (errors.length) throw new Error(errors.join('\n'))
    }
    await context.close()
  }
  console.log(`52 fixture frames captured in ${out}; no prompts or daemon connections`)
} finally {
  await browser?.close()
  await server.close()
}
