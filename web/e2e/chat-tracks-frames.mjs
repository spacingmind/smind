// Isolated component fixtures served from this checkout. Never connects to a daemon.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { expect } from '@playwright/test'
import fs from 'node:fs/promises'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.env.CHAT_TRACKS_FRAMES_OUT
if (!out) throw new Error('Set CHAT_TRACKS_FRAMES_OUT to an evidence directory')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
const checks = []
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_PATH || (existsSync('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome') ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : undefined) })
  for (const width of [1280, 390]) for (const theme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width, height: 900 }, colorScheme: theme })
    const page = await context.newPage()
    page.setDefaultTimeout(60000)
    const errors = []
    page.on('pageerror', error => { errors.push(error.message); console.error(error.message) })
    await page.routeWebSocket('**/*', route => { if (new URL(route.url()).pathname === '/ws') errors.push('Fixture attempted a daemon connection'); route.close() })
    for (const state of ['mixed', 'populated', 'unsupported', 'details', 'archive-failure', 'permission']) {
      await page.goto(`${url}chat-tracks-frames.html?state=${state}`)
      const rail = page.getByTestId('chat-tracks')
      const child = rail.getByRole('button', { name: /Child tasks · 2 running/ })
      await expect(child).toBeVisible()
      await page.evaluate(() => document.fonts.ready)
      const textarea = page.locator('textarea[data-composer-input]')
      const box = await rail.boundingBox()
      const clearance = await textarea.boundingBox()
      if (!box || !clearance || box.y + box.height > clearance.y + 1 || clearance.y + clearance.height > 900) throw new Error(`Composer clearance ${width} ${theme} ${state}: ${JSON.stringify({box,clearance})}`)
      const tops = await rail.getByRole('button').evaluateAll(buttons => buttons.map(button => Math.round(button.getBoundingClientRect().top)))
      if (new Set(tops).size !== 1) throw new Error('Work rail wraps')
      if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)) throw new Error('Page overflow')
      if (width === 390) {
        await rail.focus()
        await page.keyboard.press('ArrowRight')
        await expect(rail).toBeFocused()
        checks.push(`chat_tracks_390_overflow_and_composer_clearance ${theme} ${state}`)
      }
      if (state === 'details' || state === 'archive-failure') {
        await child.focus()
        await page.keyboard.press('Enter')
        await expect(page.locator('[data-slot="sheet-content"], [data-slot="popover-content"]').getByText('Review migration safety', { exact: true })).toBeVisible()
        await expect(page.locator(width === 390 ? '[data-slot="sheet-content"]' : '[data-slot="popover-content"]')).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(child).toBeFocused()
        await page.keyboard.press('Enter')
        checks.push(`chat_tracks_keyboard_sheet_popover_and_focus_return ${width} ${theme}`)
      }
      if (state === 'unsupported') {
        await rail.getByRole('button', { name: 'Other feeds · not reported' }).click()
        await expect(page.getByText('Unsupported', { exact: true })).toHaveCount(3)
      }
      if (state === 'archive-failure') {
        await page.getByRole('button', { name: 'Archive finished', exact: true }).click()
        await page.getByTestId('dialog-archive-finished-confirm').click()
        await expect(page.getByTestId('archive-finished-failures')).toContainText('Checkpoint failed; worktree retained')
      }
      if (state === 'permission') {
        await expect(page.getByTestId('pending-permission')).toBeVisible()
        const pending = await page.getByTestId('pending-permission').boundingBox()
        if (pending.y + pending.height > box.y + 1) throw new Error('Permission overlaps rail')
      }
      await expect(page.getByText(/Cannot read properties/)).toHaveCount(0)
      await page.screenshot({ path: path.join(out, `${state}-${width}-${theme}.png`), fullPage: true, animations: 'disabled' })
      if (errors.length) throw new Error(errors.join('\n'))
      console.log(`PASS ${state} ${width} ${theme}`)
    }
    await context.close()
  }
  await fs.writeFile(path.join(out, 'checks.json'), JSON.stringify(checks, null, 2))
  console.log('PASS chat_tracks_390_overflow_and_composer_clearance')
  console.log('PASS chat_tracks_keyboard_sheet_popover_and_focus_return')
} finally {
  await browser?.close()
  await server.close()
}
