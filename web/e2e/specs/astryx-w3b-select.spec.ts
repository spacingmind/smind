import { mkdirSync } from 'node:fs'
import path from 'node:path'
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
  await page.keyboard.press('ArrowDown')
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()
  await expect(trigger).toHaveAttribute('aria-haspopup', 'listbox')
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
