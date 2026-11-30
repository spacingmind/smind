import { mkdirSync } from 'node:fs'
import { homedir } from 'node:os'
import path from 'node:path'
import type { Locator, Page } from '@playwright/test'
import { expect, test } from '../fixtures/test'

// Frames live under ~/.smind/dogfood/astryx-wave2/menus (never /tmp).
const SHOTS = path.join(homedir(), '.smind', 'dogfood', 'astryx-wave2', 'menus')

async function surface(el: Locator) {
  return el.evaluate((node) => {
    const c = getComputedStyle(node)
    const probe = document.createElement('div')
    probe.style.background = 'var(--menu)'
    document.body.appendChild(probe)
    const menuVar = getComputedStyle(probe).backgroundColor
    probe.remove()
    return {
      bg: c.backgroundColor,
      menuVar,
      border: c.borderTopWidth,
      radius: c.borderTopLeftRadius,
      padding: c.paddingTop,
      shadow: c.boxShadow,
    }
  })
}

async function itemStyle(el: Locator) {
  return el.evaluate((node) => {
    const c = getComputedStyle(node)
    return {
      radius: c.borderTopLeftRadius,
      paddingTop: c.paddingTop,
      paddingLeft: c.paddingLeft,
      color: c.color,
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
  // Let the 150ms entrance fade finish so the saved frame is at full opacity.
  await page.waitForTimeout(250)
  await page.screenshot({ path: path.join(SHOTS, `${name}-${projectName}.png`) })
}

test('W2-05 dropdown and context menu surfaces match pre-migration styles light and dark', async ({ app }, testInfo) => {
  const { page } = app
  const wide = (page.viewportSize()?.width ?? 0) >= 768
  await app.openApp()
  await app.openTask('idle-done')

  // 1. DropdownMenu: header task menu (present at both 1280 and 390).
  const trigger = page.getByTestId('app-header-task-menu').first()
  await expect(trigger).toBeVisible()
  await trigger.click()

  const menu = page.getByTestId('app-header-task-menu-content')
  await expect(menu).toBeVisible()
  const s = await surface(menu)
  expect(s.bg).toBe(s.menuVar)
  expect(s.border).toBe('1px')
  expect(s.radius).toBe('8px')
  expect(s.padding).toBe('4px')
  expect(s.shadow).not.toBe('none')
  expect(await hitCentre(menu)).toBe(true)

  const firstItem = menu.locator('[data-slot="dropdown-menu-item"]').first()
  await expect(firstItem).toBeVisible()
  const is = await itemStyle(firstItem)
  expect(is.radius).toBe('6px')
  expect(is.paddingTop).toBe('6px')
  expect(is.paddingLeft).toBe('8px')

  await shot(page, 'dropdown', testInfo.project.name)

  // No live region left behind inside the dropdown menu.
  await expect(page.locator('[data-slot="dropdown-menu-content"] [aria-live], [data-slot="dropdown-menu-content"] [role="status"]')).toHaveCount(0)

  // Keyboard navigation + Escape close.
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Escape')
  await expect(menu).toHaveCount(0)

  // 2. ContextMenu: right-click a workspace tab on wide viewports.
  if (wide) {
    const tab = page.locator('[data-testid^="workspace-tab-"]').first()
    await expect(tab).toBeVisible()
    await tab.click({ button: 'right' })
    const ctxMenu = page.locator('[data-slot="context-menu-content"]').first()
    await expect(ctxMenu).toBeVisible()
    const cs = await surface(ctxMenu)
    expect(cs.bg).toBe(cs.menuVar)
    expect(cs.border).toBe('1px')
    expect(cs.radius).toBe('8px')
    expect(cs.padding).toBe('4px')
    expect(cs.shadow).not.toBe('none')
    expect(await hitCentre(ctxMenu)).toBe(true)
    await shot(page, 'context', testInfo.project.name)
    await expect(page.locator('[data-slot="context-menu-content"] [aria-live], [data-slot="context-menu-content"] [role="status"]')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(ctxMenu).toHaveCount(0)
  }
})

test('W2-06 dropdown menu opened inside a dialog passes center hit-test and keyboard navigation', async ({ app }, testInfo) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')

  // Open Settings modal at the Agents/Profiles section.
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'agents' } })))
  const settingsDialog = page.getByTestId('settings-dialog')
  await expect(settingsDialog).toBeVisible()
  await expect(page.getByTestId('settings-section-profiles')).toBeVisible()

  // Ensure at least one profile row exists so its actions DropdownMenu is rendered inside the Dialog.
  let menuTrigger = settingsDialog.locator('[data-testid^="profile-menu-"]').first()
  if ((await menuTrigger.count()) === 0) {
    await page.getByTestId('profile-new-button').click()
    await page.getByTestId('profile-form-name').fill('Wave2MenuCheck')
    await page.getByTestId('profile-form-submit').click()
    menuTrigger = settingsDialog.locator('[data-testid^="profile-menu-"]').first()
  }
  await expect(menuTrigger).toBeVisible({ timeout: 5_000 })
  await menuTrigger.click()

  const menu = page.locator('[data-slot="dropdown-menu-content"]').last()
  await expect(menu).toBeVisible()

  // Center hit-test proves the menu paints above the dialog, and it must stay anchored near its trigger.
  expect(await hitCentre(menu)).toBe(true)
  const [trigBox, menuBox] = await Promise.all([menuTrigger.boundingBox(), menu.boundingBox()])
  expect(trigBox).not.toBeNull()
  expect(menuBox).not.toBeNull()
  expect(Math.abs(menuBox!.y - (trigBox!.y + trigBox!.height))).toBeLessThan(40)
  expect(Math.abs(menuBox!.x + menuBox!.width - (trigBox!.x + trigBox!.width))).toBeLessThan(40)

  await shot(page, 'dropdown-in-dialog', testInfo.project.name)

  // Keyboard navigation inside the dialog's menu + Escape closes the menu without closing the dialog.
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Escape')
  await expect(menu).toHaveCount(0)
  await expect(settingsDialog).toBeVisible()
})
