import { expect, test } from '../fixtures/test'

test('A-14 New task with nothing selected: the workspace row "+" opens the dialog in that workspace', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  await app.openNewTask('alpha')
  await expect(page.getByTestId('dialog-new-task-title-input')).toBeVisible()
  await expect(page.getByRole('dialog').last()).toContainText('in alpha')
})

test('A-14 New task with nothing selected: the palette offers one entry per workspace, never a bare generic one', async ({ app }) => {
  const { page } = app
  // Home: no task selected, so nothing tells the app which workspace a new task belongs in.
  await app.openApp()
  await page.keyboard.press('ControlOrMeta+k')
  await expect(page.getByTestId('command-palette')).toBeVisible()
  await page.getByTestId('command-palette-input').fill('New task')
  const rows = page.getByTestId('command-palette-row')
  // Several seeded workspaces: each one has its own named entry, and no entry is a workspace-less "New task".
  await expect(rows.filter({ hasText: /^New task in alpha$/ })).toHaveCount(1)
  await expect(rows.filter({ hasText: /^New task in beta$/ })).toHaveCount(1)
  await expect(rows.filter({ hasText: /^New task$/ })).toHaveCount(0)
  await rows.filter({ hasText: /^New task in beta$/ }).click()
  await expect(page.getByTestId('command-palette')).toBeHidden()
  await expect(page.getByTestId('dialog-new-task-title-input')).toBeVisible()
  await expect(page.getByRole('dialog').last()).toContainText('in beta')
})
