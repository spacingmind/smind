import { expect, test } from '../fixtures/test'

// UAT A-14 (J06): "New task" with nothing selected must open the New task
// dialog, not the generic command palette. With several workspaces and no
// selected task the first workspace is the target, and the dialog's own
// description names it so the choice is visible.
test('UAT A-14: New task with nothing selected opens the New task dialog, not the palette', async ({ app }) => {
  const { page } = app
  // No hash: a fresh load selects no task, so the quick action has no target.
  await app.openApp()
  await expect(page.locator('[aria-current="true"][data-testid="sidebar-task-row"]')).toHaveCount(0)

  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()

  // The palette must NOT open (the reverted behaviour); the dialog must.
  await expect(page.getByTestId('command-palette')).toHaveCount(0)
  const titleInput = page.getByTestId('dialog-new-task-title-input')
  await expect(titleInput).toBeVisible()
  await expect(titleInput).toBeFocused()

  // The first seeded workspace (alpha) is the target and is named in the dialog.
  await expect(page.getByRole('dialog')).toContainText('alpha')

  await page.getByTestId('dialog-new-task-cancel').click()
  await expect(titleInput).toHaveCount(0)
})

test('UAT A-14: New task still targets the selected task\'s workspace', async ({ app }) => {
  const { page } = app
  await app.openApp()
  // beta-first lives in the beta workspace, not the first one (alpha).
  await app.openTask('beta-first')

  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()

  // The selected task wins over the first workspace, so the dialog names beta.
  await expect(page.getByTestId('dialog-new-task-title-input')).toBeVisible()
  await expect(page.getByRole('dialog')).toContainText('beta')
})
