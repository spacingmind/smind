import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { type Page } from '@playwright/test'
import { expect, test } from '../fixtures/test'

const frames = process.env.ASTRYX_3B_FRAMES_DIR

test('W3B-01 Select listbox supports keyboard, pointer, focus return and theme surfaces', async ({ app }, info) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  const trigger = page.locator('[role="combobox"][aria-label="Permission mode"]').first()
  await expect(trigger).toBeVisible()
  await page.mouse.move(page.viewportSize()!.width / 2, 5)
  await trigger.focus()
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await page.keyboard.press('ArrowDown')
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()
  await expect(trigger).toHaveAttribute('aria-haspopup', 'listbox')
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  const id = await trigger.getAttribute('aria-controls')
  await expect(list).toHaveAttribute('id', id!)
  await expect(list).toHaveCSS('border-top-width', '1px')
  await expect(list).toHaveCSS('padding-top', '4px')
  expect(await list.evaluate((el) => {
    const r = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
  })).toBe(true)
  await expect(list.getByRole('option', { selected: true })).toBeFocused()
  await page.keyboard.press('End')
  await expect(list.getByRole('option').last()).toBeFocused()
  await page.keyboard.press('Home')
  await expect(list.getByRole('option').first()).toBeFocused()
  if (frames) {
    mkdirSync(frames, { recursive: true })
    await expect(list).toHaveCSS('opacity', '1')
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-select-${info.project.name}.png`) })
  }
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await trigger.click()
  await expect(list).toBeVisible()
  await list.getByRole('option').first().click()
  await expect(list).toHaveCount(0)
  if (frames && page.viewportSize()!.width === 1280) {
    await page.setViewportSize({ width: 800, height: 520 })
    await trigger.click()
    await expect(list).toBeVisible()
    await expect(list).toHaveCSS('opacity', '1')
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-select-min-${info.project.name}.png`) })
    await page.keyboard.press('Escape')
  }
})

// The usage account picker (Settings -> Usage) is the only Select that lives in a
// full-bleed sheet (any window at or below 860px wide, the 390px projects here)
// and only exists with more than one account. Every account.usage request is
// answered locally with two accounts; nothing else is touched, so no vendor is
// ever called (the ambient-quota spec's stub pattern).
const twoAccountUsage = (start: number) => ({
  enabled: true,
  ttlSeconds: 300,
  reports: [1, 2].map((n) => ({
    accountId: n,
    key: `anthropic-${n}`,
    provider: 'anthropic',
    displayName: n === 1 ? 'main' : 'second',
    credentialType: 'oauth',
    stale: false,
    nextRefreshAt: null,
    refreshBlocked: null,
    inFlight: false,
    lastError: null,
    report: {
      v: 2,
      status: 'available',
      planLabel: 'Max',
      fetchedAt: new Date(start - 60_000).toISOString(),
      windows: [
        {
          id: 'five_hour',
          label: '5-hour',
          usedPct: 20 * n,
          remainingPct: 100 - 20 * n,
          resetsAt: new Date(start + 2 * 3600_000).toISOString(),
          durationSeconds: 18000,
        },
      ],
    },
  })),
})

async function stubUsageAccounts(page: Page) {
  const start = Date.now()
  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    ws.onMessage((m) => {
      let msg: { id?: string | number; method?: string }
      try {
        msg = JSON.parse(String(m))
      } catch {
        return server.send(m)
      }
      if (msg.method === 'account.usage') return ws.send(JSON.stringify({ id: msg.id, result: twoAccountUsage(start) }))
      server.send(m)
    })
    server.onMessage((m) => ws.send(m))
  })
}

test('W3B-04 usage account picker in the settings sheet: hit target, selection and focus', async ({ app }, info) => {
  const { page } = app
  await stubUsageAccounts(page)
  await app.openApp()
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'usage' } })))
  const dialog = page.getByTestId('settings-dialog')
  await expect(dialog).toBeVisible()
  await expect(page.getByTestId('usage-report-1')).toBeVisible()
  await expect(page.getByTestId('usage-report-2')).toBeVisible()
  // At or below 860px wide the modal is a full-bleed sheet, the 390px audit case.
  if (page.viewportSize()!.width <= 860) {
    const size = page.viewportSize()!
    expect(await dialog.boundingBox()).toMatchObject({ x: 0, y: 0, width: size.width, height: size.height })
  }
  const trigger = page.getByTestId('usage-account-filter-trigger')
  await expect(trigger).toBeVisible()
  await expect(trigger).toHaveAttribute('aria-haspopup', 'listbox')
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await trigger.focus()
  await page.keyboard.press('ArrowDown')
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  await expect(list).toHaveAttribute('id', (await trigger.getAttribute('aria-controls'))!)
  const second = list.getByTestId('usage-account-filter-item-anthropic-2')
  await expect(second).toBeVisible()
  // The hit target: the option is on top of the sheet, at least a 24px row.
  expect(
    await second.evaluate((el) => {
      const r = el.getBoundingClientRect()
      return r.height >= 24 && el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
    }),
  ).toBe(true)
  if (frames) {
    mkdirSync(frames, { recursive: true })
    await expect(list).toHaveCSS('opacity', '1')
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-usage-select-${info.project.name}.png`) })
  }
  // Keyboard selection: All accounts is focused first, then the second account.
  await expect(list.getByTestId('usage-account-filter-item-all')).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await expect(second).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(list).toHaveCount(0)
  await expect(trigger).toContainText('second')
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await expect(trigger).toBeFocused()
  // The filter took effect: only the second account's card is left.
  await expect(page.getByTestId('usage-report-1')).toHaveCount(0)
  await expect(page.getByTestId('usage-report-2')).toBeVisible()
  // Escape closes the list, keeps the sheet open and returns focus to the trigger.
  await page.keyboard.press('ArrowDown')
  await expect(list).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await expect(dialog).toBeVisible()
  await expect(trigger).toBeFocused()
  // All accounts brings both cards back.
  await trigger.click()
  await list.getByTestId('usage-account-filter-item-all').click()
  await expect(list).toHaveCount(0)
  await expect(page.getByTestId('usage-report-1')).toBeVisible()
  await expect(page.getByTestId('usage-report-2')).toBeVisible()
})

test('W3B-02 Settings Select stays above its native modal and Escape leaves the modal open', async ({ app }, info) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'agents' } })))
  const dialog = page.getByTestId('settings-dialog')
  await expect(dialog).toBeVisible()
  await page.getByTestId('profile-new-button').click()
  const trigger = page.locator('[role="combobox"][aria-label="Permission mode"]').last()
  await expect(trigger).toBeVisible()
  await trigger.click()
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()
  expect(await list.evaluate((el) => !!el.closest('dialog'))).toBe(true)
  const [triggerBox, listBox] = await Promise.all([trigger.boundingBox(), list.boundingBox()])
  expect(Math.abs(listBox!.x - triggerBox!.x)).toBeLessThan(8)
  expect(Math.abs(listBox!.y - (triggerBox!.y + triggerBox!.height))).toBeLessThan(8)
  const option = list.getByRole('option').first()
  await expect(option).toBeVisible()
  expect(await option.evaluate((el) => {
    const r = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
  })).toBe(true)
  if (frames) {
    mkdirSync(frames, { recursive: true })
    await expect(list).toHaveCSS('opacity', '1')
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-select-dialog-${info.project.name}.png`) })
  }
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await expect(dialog).toBeVisible()
  if (frames && page.viewportSize()!.width === 1280) {
    await page.setViewportSize({ width: 800, height: 520 })
    await expect.poll(async () => (await dialog.boundingBox())?.width).toBe(800)
    await expect.poll(async () => (await dialog.boundingBox())?.height).toBe(520)
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-settings-min-${info.project.name}.png`) })
  }
})

test('W3B-03 attachment preview keeps full-window layout, image hit target and dismissal', async ({ app }, info) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  const data = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = 320; canvas.height = 200
    const ctx = canvas.getContext('2d')!
    ctx.fillStyle = '#dde5ec'; ctx.fillRect(0, 0, 320, 200)
    ctx.fillStyle = '#314456'; ctx.font = '20px sans-serif'; ctx.fillText('Wave 3B preview fixture', 40, 105)
    return canvas.toDataURL('image/png').split(',')[1]
  })
  await page.getByTestId('composer-attach-input').setInputFiles({ name: 'wave-3b.png', mimeType: 'image/png', buffer: Buffer.from(data, 'base64') })
  const preview = page.getByRole('button', { name: 'Preview wave-3b.png' })
  await expect(preview).toBeVisible()
  await preview.click()
  const lightbox = page.getByTestId('attachment-lightbox')
  await expect(lightbox).toBeVisible()
  await expect(lightbox).toHaveCSS('border-top-width', '0px')
  await expect(lightbox).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
  const box = await lightbox.boundingBox()
  expect(box).toMatchObject({ x: 0, y: 0, width: page.viewportSize()!.width, height: page.viewportSize()!.height })
  await lightbox.getByRole('img').click()
  await expect(lightbox).toBeVisible()
  if (frames) await page.screenshot({ path: path.join(frames, `WEB-HARNESS-lightbox-${info.project.name}.png`) })
  await page.keyboard.press('Escape')
  await expect(lightbox).toHaveCount(0)
  await preview.click()
  await page.getByTestId('attachment-lightbox-close').click()
  await expect(lightbox).toHaveCount(0)
  await preview.click()
  await page.mouse.click(5, page.viewportSize()!.height - 5)
  await expect(lightbox).toHaveCount(0)
  if (frames && page.viewportSize()!.width === 1280) {
    await page.setViewportSize({ width: 800, height: 520 })
    await preview.click()
    await expect(lightbox).toBeVisible()
    await page.screenshot({ path: path.join(frames, `WEB-HARNESS-lightbox-min-${info.project.name}.png`) })
  }
})
