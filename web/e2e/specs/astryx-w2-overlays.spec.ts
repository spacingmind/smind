import { expect, test } from '../fixtures/test'

// Our Dialog is a native <dialog> in the browser's top layer. Anything outside it paints UNDER it, whatever its z-index, so a Radix
// overlay portalled to <body> (the default) opened behind the dialog that held its trigger: present in the DOM, invisible. The
// overlays now portal into the dialog (components/ui/overlay-container.tsx). jsdom and Playwright's visibility checks cannot see
// this: only a hit test at the overlay can.
test('W2-03 a select opened inside a dialog is visible above it and can be chosen', async ({ app }, testInfo) => {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()
  const dialog = page.getByRole('dialog').last()
  await expect(dialog).toBeVisible()
  await dialog.locator('[data-slot="select-trigger"]').first().click()
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()

  const hit = await list.evaluate((el) => {
    const r = el.getBoundingClientRect()
    const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)
    return { inside: !!top && el.contains(top), what: top ? `${top.tagName}[${top.getAttribute('data-slot') ?? ''}]` : 'nothing', inDialog: !!el.closest('dialog') }
  })
  expect(hit.what, 'the point at the list centre belongs to the list, not to the dialog under it').toMatch(/select-item|select-content|select-viewport/)
  expect(hit.inside).toBe(true)
  expect(hit.inDialog).toBe(true)

  // And it is usable: a pointer click on an option closes the list.
  await page.getByRole('option').first().click()
  await expect(list).toHaveCount(0)
  void testInfo
})
