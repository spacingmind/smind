import { expect, test } from '../fixtures/test'

// Pre-migration targets, measured on commit 832f670f7 (demo build, Chromium, hover on the sidebar
// footer "Add workspace" button), identical in light and dark and at 1280 / 390:
//   light: background oklch(0.269 0 none) (= var(--foreground)), color rgb(248, 248, 248) (= var(--background))
//   dark:  background oklch(0.87 0 none),                          color rgb(22, 22, 22)
//   border-radius 6px, padding 6px 12px, font-size 12px (= text-ui-sm), line-height 18px, size 108.92 x 30.
test('W2-01 the tooltip surface equals the pre-migration surface, light and dark', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  await page.getByTestId('sidebar-footer-add-workspace').hover()
  const tip = page.locator('[data-slot="tooltip-content"]')
  await expect(tip).toBeVisible()

  const got = await tip.evaluate((el) => {
    const cs = getComputedStyle(el)
    const resolve = (prop: 'backgroundColor' | 'color', value: string) => {
      const p = document.createElement('div')
      p.style[prop] = value
      document.body.appendChild(p)
      const out = getComputedStyle(p)[prop]
      p.remove()
      return out
    }
    const probe = document.createElement('div')
    probe.className = 'text-ui-sm'
    document.body.appendChild(probe)
    const uiSm = { size: getComputedStyle(probe).fontSize }
    probe.remove()
    return {
      background: cs.backgroundColor,
      color: cs.color,
      radius: cs.borderRadius,
      padding: cs.padding,
      fontSize: cs.fontSize,
      lineHeight: cs.lineHeight,
      foreground: resolve('backgroundColor', 'var(--foreground)'),
      backgroundVar: resolve('color', 'var(--background)'),
      uiSm: uiSm.size,
      role: el.getAttribute('role'),
      liveRegions: el.querySelectorAll('[aria-live], [role="status"]').length,
    }
  })
  expect(got.background).toBe(got.foreground)
  expect(got.color).toBe(got.backgroundVar)
  expect(got.radius).toBe('6px')
  expect(got.padding).toBe('6px 12px')
  expect(got.fontSize).toBe(got.uiSm)
  expect(got.lineHeight).toBe('18px')
  expect(got.role).toBe('tooltip')
  expect(got.liveRegions).toBe(0)
  await expect(page.getByTestId('sidebar-footer-add-workspace')).toHaveAttribute('aria-describedby', /\S/)

  await page.mouse.move(0, 0)
  await expect(tip).toHaveCount(0)
})

// A click leaves the pointer over its trigger. Radix closed the tooltip on the press and kept it closed until the pointer left;
// the Astryx-backed wrapper once skipped that close when the click followed the hover in the same tick (a stale `open`), so the
// tooltip stayed open over the screen the click opened. An open top-layer tooltip also makes an axe scan about ten times slower,
// which timed out the Inbox contrast scan on the slower CI runner.
test('W2-02 a click on a trigger closes its tooltip and it stays closed while the pointer stays', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  await page.getByTestId('sidebar-footer-inbox').click()
  await expect(page.getByTestId('inbox-screen')).toBeVisible()
  await expect(page.locator('[data-slot="tooltip-content"]')).toHaveCount(0)
  // Not a one-off: still closed after the page settled.
  await expect.poll(() => page.locator('[data-slot="tooltip-content"]').count(), { intervals: [100, 200, 400], timeout: 1200 }).toBe(0)
})
