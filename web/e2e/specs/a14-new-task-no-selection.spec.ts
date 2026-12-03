import { expect, test } from '../fixtures/test'

test('A-14 New task with nothing selected opens the palette filtered to New task', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  // ensure more than one workspace so the quick action falls through to the palette
  // (the seeded daemon provides alpha/beta/gamma)
  await page.getByTestId('sidebar-quick-new-task').click()
  await expect(page.getByTestId('command-palette')).toBeVisible()
  await expect(page.getByTestId('command-palette-input')).toHaveValue('New task')
})