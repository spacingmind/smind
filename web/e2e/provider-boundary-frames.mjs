// Isolated component fixtures for #1147 served from this checkout. Never connects to a daemon.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { expect } from '@playwright/test'
import fs from 'node:fs/promises'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.env.PROVIDER_BOUNDARY_FRAMES_OUT
if (!out) throw new Error('Set PROVIDER_BOUNDARY_FRAMES_OUT to an evidence directory')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_PATH || (existsSync('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome') ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : undefined) })
  for (const width of [1280, 390]) for (const theme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width, height: 800 }, colorScheme: theme })
    const page = await context.newPage()
    page.setDefaultTimeout(60000)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.routeWebSocket('**/*', route => { if (new URL(route.url()).pathname === '/ws') errors.push('Fixture attempted a daemon connection'); route.close() })
    for (const state of ['native', 'summary', 'summary-open']) {
      await page.goto(`${url}provider-boundary-frames.html?state=${state}`)
      await page.evaluate(() => document.fonts.ready)
      const divider = page.getByTestId('provider-boundary-divider')
      await expect(divider).toBeVisible()
      if (state === 'native') {
        await expect(divider).toContainText('resumed its own session')
        await expect(page.getByTestId('provider-boundary-summary')).toHaveCount(0)
      } else {
        await expect(divider).toContainText('earlier turns carried as a summary')
        await expect(page.getByTestId('provider-boundary-summary')).toBeVisible()
      }
      if (state === 'summary-open') {
        await page.getByTestId('provider-boundary-summary').getByText('Show the summary').click()
        await expect(page.getByTestId('provider-boundary-summary')).toContainText('trimmed it to 2 MB')
      }
      await page.getByTestId('provider-boundary').scrollIntoViewIfNeeded()
      if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)) throw new Error(`Page overflow ${width} ${theme} ${state}`)
      await page.screenshot({ path: path.join(out, `${state}-${width}-${theme}.png`), fullPage: true, animations: 'disabled' })
      if (errors.length) throw new Error(errors.join('\n'))
      console.log(`PASS ${state} ${width} ${theme}`)
    }
    await context.close()
  }
} finally {
  await browser?.close()
  await server.close()
}
