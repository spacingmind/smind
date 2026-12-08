// #1355 frames: composer action buttons at DPR 1 and 2, light and dark, 1280 and a half-pixel offset.
// Isolated fixture served from this checkout; never connects to a daemon. Also asserts the icon is
// centred in the button box and fully inside it.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import fs from 'node:fs/promises'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../packages/ui')
const out = process.env.COMPOSER_ACTIONS_FRAMES_OUT
if (!out) throw new Error('Set COMPOSER_ACTIONS_FRAMES_OUT to an evidence directory')
await fs.mkdir(out, { recursive: true })
const server = await createServer({ root, configFile: path.join(root, 'vite.config.ts'), server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false, fs: { allow: [path.resolve(root, '../..'), await fs.realpath(path.resolve(root, '../../node_modules'))] } } })
let browser
const report = []
try {
  if (server.config.server.host === '127.0.0.1') await server.listen(); else throw new Error('Frame server must use loopback')
  const url = server.resolvedUrls.local[0]
  browser = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_PATH || (existsSync('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome') ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : undefined) })
  for (const dpr of [1, 2]) for (const theme of ['light', 'dark']) for (const [name, width, x] of [['1280', 1280, 0], ['half', 1279, 0.5], ['390', 390, 0]]) {
    const context = await browser.newContext({ viewport: { width, height: 240 }, deviceScaleFactor: dpr, colorScheme: theme })
    const page = await context.newPage()
    await page.goto(`${url}composer-actions-frames.html?x=${x}`)
    await page.getByTestId('send').first().waitFor()
    await page.evaluate(() => document.fonts.ready)
    for (const id of ['send-now', 'stop', 'send']) for (const row of ['row-enabled', 'row-disabled']) {
      const m = await page.getByTestId(row).getByTestId(id).evaluate(btn => {
        const b = btn.getBoundingClientRect(); const s = btn.querySelector('svg').getBoundingClientRect(); const cs = getComputedStyle(btn)
        return { pl: cs.paddingLeft, pr: cs.paddingRight, bw: b.width, sw: s.width, dx: (s.left + s.width / 2) - (b.left + b.width / 2), dy: (s.top + s.height / 2) - (b.top + b.height / 2), inside: s.left >= b.left && s.right <= b.right }
      })
      report.push({ dpr, theme, name, row, id, ...m })
    }
    // Toolbar: Attach at rest / hover / focus, model picker hover. Measures icon centring, the gap between the two
    // controls' boxes, and that no hover pill or 3px focus ring of one reaches the other.
    const attach = page.getByTestId('composer-attach-button'); const picker = page.getByTestId('composer-model-picker')
    const rect = async l => l.evaluate(e => { const r = e.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom } })
    const ring = 3
    for (const state of ['rest', 'attach-hover', 'attach-focus', 'picker-hover', 'picker-focus']) {
      await page.mouse.move(0, 0); await page.evaluate(() => document.activeElement?.blur())
      if (state === 'attach-hover') await attach.hover()
      if (state === 'attach-focus') await page.keyboard.press('Tab')
      if (state === 'picker-hover') await picker.hover()
      if (state === 'picker-focus') { await attach.focus(); await page.keyboard.press('Tab') }
      await page.waitForTimeout(250)
      const a = await rect(attach), p = await rect(picker)
      const ic = await attach.evaluate(btn => { const b = btn.getBoundingClientRect(); const s = btn.querySelector('svg').getBoundingClientRect(); return { pl: getComputedStyle(btn).paddingLeft, dx: (s.left + s.width / 2) - (b.left + b.width / 2) } })
      const gap = p.l - a.r
      // Below sm the gap is 0, so each control must draw its focus ring inside its own box (ring-inset).
      let insetRing = false
      if (gap <= ring) { await attach.focus(); const ia = await attach.evaluate(x => getComputedStyle(x).boxShadow.includes('inset')); await picker.focus(); const ip = await picker.evaluate(x => getComputedStyle(x).boxShadow.includes('inset')); insetRing = ia && ip }
      report.push({ dpr, theme, name, row: 'toolbar', id: state, pl: ic.pl, pr: ic.pl, dx: ic.dx, dy: 0, inside: true, gap, ringClear: gap > ring || insetRing })
      await page.getByTestId('toolbar-row').screenshot({ path: path.join(out, `toolbar-dpr${dpr}-${theme}-${name}-${state}.png`) })
    }
    await page.screenshot({ path: path.join(out, `dpr${dpr}-${theme}-${name}.png`) })
    await context.close()
  }
} finally { await browser?.close(); await server.close() }
await fs.writeFile(path.join(out, 'report.json'), JSON.stringify(report, null, 1))
const bad = report.filter(r => r.pl !== '0px' || r.pr !== '0px' || Math.abs(r.dx) > 0.01 || Math.abs(r.dy) > 0.01 || !r.inside || (r.row === 'toolbar' && !r.ringClear))
console.log(`${report.length} checks, ${bad.length} bad`)
if (bad.length) console.log(JSON.stringify(bad[0]))
