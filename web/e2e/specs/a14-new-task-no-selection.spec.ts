import { expect, test } from '../fixtures/test'

test('A-14 New task with nothing selected: the workspace row "+" opens the dialog in that workspace', async ({ app }) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  await app.openNewTask('alpha')
  await expect(page.getByTestId('dialog-new-task-title-input')).toBeVisible()
  await expect(page.getByRole('dialog').last()).toContainText('in alpha')
})
