import { expect, test } from '../fixtures/test'

// A-15 (#1077): "Add project" with a path that is not there. A submit before the folder check judged the path (Enter
// straight from the field, no blur) reaches the daemon, whose answer is Go's raw stat error
// (`workspace path "/x": stat /x: no such file or directory`). The person reads plain wording instead.
test('A-15 a bad path in Add project shows plain wording, not the raw server text', async ({ app }, testInfo) => {
  const { page } = app
  await app.openApp()
  await app.openDrawer()
  if (app.narrow) {
    // At 390 the sidebar is a closed sheet; every entry point lands on this same event (create-project-c1.spec.ts).
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-quick-new-workspace').click()
  }
  const dialog = page.getByTestId('add-project-dialog')
  await expect(dialog).toBeVisible()

  const missing = `/nonexistent-a15-${testInfo.project.name}-${Date.now()}`
  const input = page.getByTestId('add-project-path-input')
  await input.fill(missing)
  await input.press('Enter')

  // Either the folder check got there first (its hint) or the daemon refused the create (the error row): both are
  // the same plain sentence.
  const plain = page.getByTestId('add-project-error').or(page.getByTestId('add-project-hint-missing'))
  await expect(plain.first()).toContainText(/This folder does not exist on /)
  await expect(dialog).not.toContainText('no such file')
  await expect(dialog).not.toContainText(/\bstat \//)
  await expect(dialog).not.toContainText('workspace path')
  // The dialog stays usable with the typed path kept.
  await expect(input).toHaveValue(missing)
})
