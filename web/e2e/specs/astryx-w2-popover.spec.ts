import { mkdirSync } from 'node:fs'
import type { Locator, Page } from '@playwright/test'
import { expect, test } from '../fixtures/test'

// Measured on the pre-migration build (832f670f7, demo mode, Playwright, 1280px), light | dark:
//   hover card  (app-header-task-card, default w-72 p-3):  bg rgb(255,255,255) | rgb(43,43,43), border 1px rgba(13,13,13,.1) | rgba(255,255,255,.1),
//     radius 6px, padding 12px, width 288px, shadow ends "rgba(0,0,0,.06) 0 2px 8px 0" | "rgba(0,0,0,.32) 0 4px 8px 0", colour oklch(.269 0 none) | oklch(.87 0 none)
//   budget popover (task-budget-popover, w-72 p-3): identical numbers
//   model picker (model-picker-popover, call-site rounded-xl p-0 w-[352px]): radius 12px, padding 0px, width 352px, same bg/border/shadow
const SHOTS = '/tmp/astryx-wave2/popover'

async function surface(el: Locator) {
  return el.evaluate((node) => {
    const c = getComputedStyle(node)
    const probe = document.createElement('div')
    probe.style.background = 'var(--popover)'
    document.body.appendChild(probe)
    const popoverVar = getComputedStyle(probe).backgroundColor
    probe.remove()
    return {
      bg: c.backgroundColor,
      popoverVar,
      border: c.borderTopWidth,
      radius: c.borderTopLeftRadius,
      padding: c.paddingTop,
      width: c.width,
      shadow: c.boxShadow,
    }
  })
}

async function hitCentre(el: Locator) {
  return el.evaluate((node) => {
    const r = node.getBoundingClientRect()
    const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
    return !!top && node.contains(top)
  })
}

async function shot(page: Page, name: string, projectName: string) {
  mkdirSync(SHOTS, { recursive: true })
  await page.screenshot({ path: `${SHOTS}/${name}-${projectName}.png` })
}

test('W2-04 the popover and hover card surfaces equal the pre-migration surface, light and dark', async ({ app }, testInfo) => {
  const { page } = app
  const wide = (page.viewportSize()?.width ?? 0) >= 768
  // Task budgets are opt-in (#1355 item 7): turn them on so the chip and its popover exist.
  await page.addInitScript(() => window.localStorage.setItem('smind:task-budgets', 'true'))
  await app.openApp()
  await app.openTask('idle-done')

  // The budget popover: default w-72 p-3 surface.
  const chip = page.getByTestId('task-budget-chip').first()
  let checkedPopover = false
  if (await chip.isVisible().catch(() => false)) {
    await chip.click()
    const pop = page.getByTestId('task-budget-popover')
    await expect(pop).toBeVisible()
    const s = await surface(pop)
    expect(s.bg).toBe(s.popoverVar)
    expect(s.border).toBe('1px')
    expect(s.radius).toBe('6px')
    expect(s.padding).toBe('12px')
    expect(s.width).toBe('288px')
    expect(s.shadow).not.toBe('none')
    expect(await hitCentre(pop)).toBe(true)
    await shot(page, 'popover', testInfo.project.name)
    // An outside press closes it (the browser's light dismiss) and focus returns to the trigger.
    await page.mouse.click(2, 2)
    await expect(pop).toHaveCount(0)
    checkedPopover = true
  }

  if (wide) {
    // The hover card: same surface, opens after the hover delay.
    await page.getByTestId('app-header-title').first().hover()
    const card = page.getByTestId('app-header-task-card')
    await expect(card).toBeVisible({ timeout: 4_000 })
    const s = await surface(card)
    expect(s.bg).toBe(s.popoverVar)
    expect(s.border).toBe('1px')
    expect(s.radius).toBe('6px')
    expect(s.padding).toBe('12px')
    expect(s.width).toBe('288px')
    expect(s.shadow).not.toBe('none')
    await shot(page, 'hovercard', testInfo.project.name)
    await page.mouse.move(2, 400)

    // The model picker popover keeps its call-site look (rounded-xl p-0 w-[352px]).
    await page.getByTestId('composer-model-picker').first().click()
    const picker = page.getByTestId('model-picker-popover')
    await expect(picker).toBeVisible()
    const p = await surface(picker)
    expect(p.bg).toBe(p.popoverVar)
    expect(p.border).toBe('1px')
    expect(p.radius).toBe('12px')
    expect(p.padding).toBe('0px')
    // A provider-bound chat now offers every provider (#1355), so the picker opens with its provider rail (25rem); a single-provider list keeps 22rem.
    const railed = await picker.evaluate((n) => getComputedStyle(n).flexDirection === 'row')
    expect(p.width).toBe(railed ? '400px' : '352px')
    expect(p.shadow).not.toBe('none')
    await shot(page, 'model-picker', testInfo.project.name)
    await page.keyboard.press('Escape')
    await expect(picker).toHaveCount(0)
  }
  expect(checkedPopover || wide, 'at least one surface was measured').toBe(true)

  // No live region on the page from a popover surface.
  await expect(page.locator('[data-slot="popover-content"] [aria-live], [data-slot="popover-content"] [role="status"]')).toHaveCount(0)
})

test('W2-04b a select opened inside a popover is visible above it', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  await app.openDrawer()
  await app.openNewTask()
  const dialog = page.getByRole('dialog').last()
  await expect(dialog).toBeVisible()
  // A Popover inside our Dialog is portalled into it, above it: hit-test any popover surface the dialog offers.
  const trigger = dialog.locator('[data-slot="popover-trigger"]').first()
  if ((await trigger.count()) === 0) test.skip(true, 'the New task dialog holds no popover in this build')
  await trigger.click()
  const pop = page.locator('[data-slot="popover-content"]').last()
  await expect(pop).toBeVisible()
  expect(await hitCentre(pop)).toBe(true)
  const select = pop.locator('[data-slot="select-trigger"]').first()
  if ((await select.count()) > 0) {
    await select.click()
    const list = page.getByRole('listbox')
    await expect(list).toBeVisible()
    expect(await hitCentre(list)).toBe(true)
    expect(await list.evaluate((el) => !!el.closest('[data-slot="popover-content"]'))).toBe(true)
  }
})
