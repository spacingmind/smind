import { mkdirSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import type { Locator, Page } from '@playwright/test'
import { expect, test } from '../fixtures/test'

const SHOTS = join(homedir(), '.smind', 'dogfood', 'astryx-wave3')

async function resolveCssColor(page: Page, varExpr: string): Promise<string> {
  return page.evaluate((expr) => {
    const probe = document.createElement('div')
    probe.style.backgroundColor = expr
    document.body.appendChild(probe)
    const color = getComputedStyle(probe).backgroundColor
    probe.remove()
    return color
  }, varExpr)
}

async function hitCentre(el: Locator) {
  return el.evaluate((node) => {
    const r = node.getBoundingClientRect()
    const cx = Math.min(Math.max(r.x + r.width / 2, 1), window.innerWidth - 1)
    const cy = Math.min(Math.max(r.y + r.height / 2, 1), window.innerHeight - 1)
    const top = document.elementFromPoint(cx, cy)
    return {
      inside: !!top && node.contains(top),
      tag: top ? `${top.tagName}[${top.getAttribute('data-slot') ?? ''}]` : 'nothing',
    }
  })
}

async function shot(page: Page, name: string, projectName: string) {
  mkdirSync(SHOTS, { recursive: true })
  await page.screenshot({ path: join(SHOTS, `${name}-${projectName}.png`) })
}

test('W3-01 tabs, separator, and segmented control keep computed-style parity light and dark', async ({ app }, testInfo) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')

  // Workspace flat TabsList + active TabsTrigger parity.
  const tabList = page.locator('[data-slot="tabs-list"][data-variant="flat"]').first()
  await expect(tabList).toBeVisible()
  await expect(tabList).toHaveAttribute('role', 'tablist')

  const activeTab = tabList.locator('[role="tab"][aria-selected="true"]').first()
  await expect(activeTab).toBeVisible()
  const selectedVar = await resolveCssColor(page, 'var(--selected)')
  const tabStyles = await activeTab.evaluate((node) => {
    const c = getComputedStyle(node)
    return {
      bg: c.backgroundColor,
      height: c.height,
      radius: c.borderTopLeftRadius,
      ariaSelected: node.getAttribute('aria-selected'),
    }
  })
  expect(tabStyles.ariaSelected).toBe('true')
  expect(tabStyles.bg).toBe(selectedVar)
  expect(tabStyles.height).toBe('28px')
  expect(tabStyles.radius).toBe('6px')
  await shot(page, 'workspace-tabs', testInfo.project.name)

  // Open Quick New Task dialog to verify SegmentedControl computed styles.
  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()
  const dialog = page.getByRole('dialog').last()
  await expect(dialog).toBeVisible()

  const group = dialog.locator('[role="radiogroup"]').first()
  if ((await group.count()) > 0 && (await group.isVisible().catch(() => false))) {
    const activeRadio = group.locator('[role="radio"][aria-checked="true"]').first()
    const segStyles = await group.evaluate((node) => {
      const c = getComputedStyle(node)
      return {
        border: c.borderTopWidth,
        radius: c.borderTopLeftRadius,
        padding: c.paddingTop,
      }
    })
    expect(segStyles.border).toBe('1px')
    expect(segStyles.radius).toBe('8px')
    expect(segStyles.padding).toBe('2px')

    const radioStyles = await activeRadio.evaluate((node) => {
      const c = getComputedStyle(node)
      return {
        bg: c.backgroundColor,
        height: c.height,
        radius: c.borderTopLeftRadius,
        state: node.getAttribute('data-state'),
      }
    })
    expect(radioStyles.state).toBe('on')
    expect(radioStyles.bg).toBe(selectedVar)
    expect(radioStyles.height).toBe('28px')
    expect(radioStyles.radius).toBe('6px')
    await expect(dialog).toHaveCSS('opacity', '1')
    await shot(page, 'segmented-control', testInfo.project.name)
  }

  await page.keyboard.press('Escape')
})

test('W3-02 sheet opens in top layer, passes center hit-test, and matches surface styles light and dark', async ({ app }, testInfo) => {
  const { page } = app
  const wide = (page.viewportSize()?.width ?? 0) >= 768
  await app.openApp()
  await app.openTask('idle-done')

  const sidebarVar = await resolveCssColor(page, 'var(--sidebar)')
  const popoverVar = await resolveCssColor(page, 'var(--popover)')

  if (!wide) {
    // Mobile sidebar Sheet (side="left") opens as a native top-layer <dialog>.
    await app.openDrawer()
    const sheet = page.locator('dialog[data-slot="sidebar"]')
    await expect(sheet).toBeVisible()
    await expect(sheet).toHaveAttribute('data-side', 'left')
    await expect(sheet).toHaveAttribute('data-state', 'open')

    const sheetStyles = await sheet.evaluate((node) => {
      const c = getComputedStyle(node)
      return {
        tagName: node.tagName,
        bg: c.backgroundColor,
        shadow: c.boxShadow,
        pointerEvents: c.pointerEvents,
        hasOverlayRoot: !!node.querySelector('[data-slot="overlay-root"]'),
        liveRegions: node.querySelectorAll('[aria-live], [role="status"]').length,
      }
    })
    expect(sheetStyles.tagName).toBe('DIALOG')
    expect(sheetStyles.bg).toBe(sidebarVar)
    expect(sheetStyles.shadow).not.toBe('none')
    expect(sheetStyles.pointerEvents).toBe('auto')
    expect(sheetStyles.hasOverlayRoot).toBe(true)
    expect(sheetStyles.liveRegions).toBe(0)

    const hit = await hitCentre(sheet)
    expect(hit.inside, `sheet center hit landed on ${hit.tag}`).toBe(true)
    await expect(sheet).toHaveCSS('opacity', '1')
    await shot(page, 'sheet-sidebar', testInfo.project.name)

    // ScrollArea inside sidebar keeps native overflow scrolling.
    const viewport = sheet.locator('[data-slot="scroll-area-viewport"]').first()
    if ((await viewport.count()) > 0) {
      const overflowY = await viewport.evaluate((node) => getComputedStyle(node).overflowY)
      expect(overflowY).toBe('auto')
    }

    // Escape closes the sheet cleanly.
    await page.keyboard.press('Escape')
    await expect(sheet).toHaveCount(0)

    // Bottom sheet (model picker on mobile, side="bottom") passes hit test and matches bg-popover.
    const modelBtn = page.getByTestId('composer-model-picker').first()
    if (await modelBtn.isVisible().catch(() => false)) {
      await modelBtn.click()
      const bottomSheet = page.getByTestId('model-picker-sheet')
      await expect(bottomSheet).toBeVisible()
      await expect(bottomSheet).toHaveAttribute('data-side', 'bottom')
      const bStyles = await bottomSheet.evaluate((node) => {
        const c = getComputedStyle(node)
        return {
          tagName: node.tagName,
          bg: c.backgroundColor,
          shadow: c.boxShadow,
          borderTop: c.borderTopWidth,
          hasOverlayRoot: !!node.querySelector('[data-slot="overlay-root"]'),
        }
      })
      expect(bStyles.tagName).toBe('DIALOG')
      expect(bStyles.bg).toBe(popoverVar)
      expect(bStyles.shadow).not.toBe('none')
      expect(bStyles.borderTop).toBe('1px')
      expect(bStyles.hasOverlayRoot).toBe(true)

      const bHit = await hitCentre(bottomSheet)
      expect(bHit.inside, `bottom sheet center hit landed on ${bHit.tag}`).toBe(true)
      await expect(bottomSheet).toHaveCSS('opacity', '1')
      await shot(page, 'sheet-bottom', testInfo.project.name)

      await page.keyboard.press('Escape')
      await expect(bottomSheet).toHaveCount(0)
    }
  } else {
    // Wide desktop sidebar + ScrollArea viewport parity.
    const sidebarInner = page.locator('[data-slot="sidebar-inner"]').first()
    await expect(sidebarInner).toBeVisible()
    const bg = await sidebarInner.evaluate((node) => getComputedStyle(node).backgroundColor)
    expect(bg).toBe(sidebarVar)

    const viewport = page.locator('[data-slot="scroll-area-viewport"]').first()
    await expect(viewport).toBeVisible()
    const overflowY = await viewport.evaluate((node) => getComputedStyle(node).overflowY)
    expect(overflowY).toBe('auto')
    await shot(page, 'sidebar-desktop', testInfo.project.name)
  }
})
