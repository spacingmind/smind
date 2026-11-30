import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { expect, test } from '../fixtures/test'

// Uses the actual daemon handler and scratch credentials. The held listener only
// closes bridge dials: testing offer generation does not require a live relay.
test('WP-01 Settings creates a browser offer and forgets it on close', async ({ app, page }, info) => {
  const evidence = process.env.WEB_PAIR_FRAMES_DIR || path.join(os.homedir(), '.smind/dogfood/web-pair-settings')
  fs.mkdirSync(evidence, { recursive: true })
  const listener = net.createServer((socket) => socket.destroy())
  await new Promise<void>((resolve, reject) => {
    listener.once('error', reject)
    listener.listen(0, '127.0.0.1', resolve)
  })
  try {
    const port = (listener.address() as net.AddressInfo).port
    fs.writeFileSync(path.join(app.daemon.home, 'relay-connect.json'), JSON.stringify({
      v: 1, relayAddress: `127.0.0.1:${port}`, workspaceId: 'settings-frame-host',
      secretHex: 'ab'.repeat(32), fingerprint: '',
    }), { mode: 0o600 })
    await app.daemon.restart()
    fs.appendFileSync(path.join(evidence, 'scratch-pids.log'), `${app.daemon.pid()} ${app.daemon.home}\n`)
    await app.openApp()
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'daemon' } })))
    await page.getByRole('button', { name: 'Pair a web browser', exact: true }).click()
    const dialog = page.getByTestId('web-pair-dialog')
    await expect(dialog).toBeVisible()
    await dialog.getByRole('button', { name: 'Create pairing link', exact: true }).click()
    const link = dialog.getByRole('textbox', { name: 'Pairing link', exact: true })
    await expect(link).toHaveValue(/^https:\/\/app\.spacingmind\.com\/#offer=/)
    const qr = dialog.getByRole('img', { name: /QR/i })
    await expect(qr).toBeVisible()
    expect(await qr.locator('rect').evaluate((el) => getComputedStyle(el).fill)).toBe('rgb(255, 255, 255)')
    expect(await qr.locator('path').evaluate((el) => getComputedStyle(el).fill)).toBe('rgb(0, 0, 0)')
    await expect(dialog).toContainText('Treat this link like a password')
    await expect(dialog).toContainText('manual approval')
    await expect(dialog).toContainText('pair only if you trust it')
    const url = await link.inputValue()
    // No storage/cache logging: only the DOM carries the offer while open.
    expect(fs.readFileSync(path.join(app.daemon.home, 'daemon.log'), 'utf8').includes(url)).toBe(false)
    expect(await page.evaluate((value) => {
      return [localStorage, sessionStorage].some((storage) =>
        Object.keys(storage).some((key) => storage.getItem(key)?.includes(value)))
    }, url)).toBe(false)
    await page.evaluate(() => Promise.all(document.getAnimations()
      .filter((animation) => animation.effect?.getComputedTiming().iterations !== Infinity)
      .map((animation) => animation.finished.catch(() => undefined))))
    await page.screenshot({ path: path.join(evidence, `${info.project.name}.png`) })
    // Preserve the lower content too: a narrow dialog scrolls to keep the QR readable.
    await dialog.getByText(/Automatic approval is open until/).scrollIntoViewIfNeeded()
    await page.screenshot({ path: path.join(evidence, `${info.project.name}-details.png`) })
    await dialog.getByRole('button', { name: 'Close', exact: true }).first().click()
    await expect(dialog).toBeHidden()
    await page.getByRole('button', { name: 'Pair a web browser', exact: true }).click()
    await expect(dialog).toBeVisible()
    await expect(dialog.getByRole('textbox', { name: 'Pairing link', exact: true })).toHaveCount(0)
    await expect(dialog.getByRole('img', { name: /QR/i })).toHaveCount(0)
  } finally {
    await new Promise<void>((resolve, reject) => listener.close((error) => error ? reject(error) : resolve()))
  }
})
