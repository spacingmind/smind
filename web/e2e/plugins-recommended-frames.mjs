// Fixture-only browser frames for the Settings > Plugins Recommended card
// (#1473). No daemon, provider process, credentials or prompts: the fixture
// page answers every call from a fake client. Captures the three card states
// (card with the switch on, card with the switch off, after install) in both
// themes.
//
// Usage: node e2e/plugins-recommended-frames.mjs <out-dir> [chromium-path]
import { createServer } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
// Output directory: first argument, or PLUGINS_RECOMMENDED_FRAMES_OUT.
const out = process.argv[2] ?? process.env.PLUGINS_RECOMMENDED_FRAMES_OUT
if (!out) throw new Error('Pass an evidence directory (or set PLUGINS_RECOMMENDED_FRAMES_OUT)')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.argv[3] ?? process.env.PW_CHROMIUM_PATH ?? undefined })
  const states = [
    { id: 'card', marker: 'Adds 14 skills' },
    { id: 'off', marker: 'Plugins are off' },
    { id: 'installed', marker: 'What it does' },
  ]
  for (const state of states) for (const theme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: theme })
    const page = await context.newPage()
    page.setDefaultTimeout(60000)
    const errors = []
    page.on('pageerror', (error) => errors.push(error.message))
    // Fixture must never make a websocket connection to any daemon.
    await page.routeWebSocket('**/*', (route) => {
      if (new URL(route.url()).pathname === '/ws') errors.push('Fixture attempted a daemon connection')
      route.close() // Also refuse Vite's optional HMR socket; never forward a socket.
    })
    console.log(`Capturing recommended card ${state.id} ${theme}`)
    await page.goto(`${url}plugins-recommended-frames.html?state=${state.id}`)
    await page.locator('[data-frame-ready]').waitFor()
    await page.getByText(state.marker).first().waitFor()
    await page.evaluate(() => document.fonts.ready)
    await page.screenshot({ path: path.join(out, `plugins-recommended-${state.id}-${theme}.png`), fullPage: true, animations: 'disabled' })
    if (errors.length) throw new Error(errors.join('\n'))
    await context.close()
  }
  console.log(`6 fixture frames captured in ${out}; no prompts or daemon connections`)
} finally {
  await browser?.close()
  await server.close()
}
