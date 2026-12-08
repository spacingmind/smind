// #1355 item 10 frames: the real Composer on a GLM-bound chat. Picker open with several providers, a cross-provider
// pick (staged banner, trigger shows the staged provider, toast), and a gate error on send (error toast, nothing staged).
// DPR 1 and 2, light and dark, 1280 and 390. Isolated fixture served from this checkout; no daemon.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs/promises'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.env.COMPOSER_PROVIDER_FRAMES_OUT
if (!out) throw new Error('Set COMPOSER_PROVIDER_FRAMES_OUT to an evidence directory')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
const report = []
// Below sm the sheet opens on the current provider's view: Back goes to the provider list first.
const goProvider = async (page, id) => {
  const back = page.getByTestId('model-picker-back')
  if (await back.count()) { await back.click(); await page.waitForTimeout(250) }
  await page.getByTestId(`model-provider-${id}`).click(); await page.waitForTimeout(300)
}
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_PATH || (existsSync('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome') ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : undefined) })
  for (const dpr of [1, 2]) for (const theme of ['light', 'dark']) for (const width of [1280, 390]) {
    const tag = `dpr${dpr}-${theme}-${width}`
    const context = await browser.newContext({ viewport: { width, height: 800 }, deviceScaleFactor: dpr, colorScheme: theme })
    const page = await context.newPage()
    await page.goto(`${url}composer-actions-frames.html?view=composer`)
    const trigger = page.getByTestId('composer-model-picker')
    await trigger.waitFor()
    await page.waitForTimeout(400)
    const sw = await page.getByTestId('composer-switch-provider').count()
    const bound = await page.getByText(/Bound to/).count()
    await page.screenshot({ path: path.join(out, `${tag}-rest.png`) })
    await trigger.click(); await page.waitForTimeout(400)
    if (await page.getByTestId('model-picker-back').count()) { await page.getByTestId('model-picker-back').click(); await page.waitForTimeout(250) }
    const providers = await page.locator('[data-testid^="model-provider-"]').count()
    await page.screenshot({ path: path.join(out, `${tag}-picker-open.png`) })
    // Search across providers: results grouped under provider headers, current model checked.
    const search = page.getByPlaceholder(/Search/).first()
    await search.fill('5'); await page.waitForTimeout(400)
    await page.screenshot({ path: path.join(out, `${tag}-picker-search.png`) })
    await search.fill(''); await page.waitForTimeout(200)
    await goProvider(page, 'claude-native')
    await page.getByTestId('model-row-claude-native:claude-opus-5-5').click(); await page.waitForTimeout(500)
    const staged = await page.getByTestId('composer-staged-switch').innerText()
    const triggerText = await trigger.innerText()
    const toastText = await page.getByText(/Switched to/).first().innerText()
    await page.screenshot({ path: path.join(out, `${tag}-staged-toast.png`) })
    report.push({ tag, switchButtons: sw, boundNotes: bound, providers, staged, triggerText, toastText })
    await context.close()
    // gate error on send
    const c2 = await browser.newContext({ viewport: { width, height: 800 }, deviceScaleFactor: dpr, colorScheme: theme })
    const p2 = await c2.newPage()
    await p2.goto(`${url}composer-actions-frames.html?view=composer&fail=1`)
    await p2.getByTestId('composer-model-picker').waitFor(); await p2.waitForTimeout(400)
    await p2.getByTestId('composer-model-picker').click(); await p2.waitForTimeout(300)
    await goProvider(p2, 'codex')
    await p2.getByTestId('model-row-codex:gpt-5').click(); await p2.waitForTimeout(300)
    await p2.locator('textarea[data-composer-input]').fill('hello')
    await p2.getByTestId('chat-send-button').click(); await p2.waitForTimeout(600)
    const errToast = await p2.getByText(/Couldn't switch provider/).count()
    const stagedAfter = await p2.getByTestId('composer-staged-switch').count()
    await p2.screenshot({ path: path.join(out, `${tag}-gate-error.png`) })
    report.push({ tag, errToast, stagedAfter })
    await c2.close()
  }
} finally { await browser?.close(); await server.close() }
await fs.writeFile(path.join(out, 'report.json'), JSON.stringify(report, null, 1))
console.log(JSON.stringify(report.slice(0, 2), null, 1))
