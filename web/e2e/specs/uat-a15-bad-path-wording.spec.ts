import path from 'node:path'
import { type App, expect, test } from '../fixtures/test'

// UAT A-15 (J05): a bad workspace path must read as a plain sentence, not the
// daemon's raw `workspace path "...": stat ...: no such file or directory`.
// The path below has a dot-only last segment, so the client's parent-listing
// check cannot judge it and the daemon refuses it at workspace.create.
async function openDialog(app: App) {
  const { page } = app
  await app.openDrawer()
  if (app.narrow) {
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-footer-add-workspace').click()
  }
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
}

test('UAT A-15: a bad path error is plain wording, never raw daemon text', async ({ app }) => {
  const { page, daemon } = app
  await app.openApp()
  await openDialog(app)

  const hidden = path.join(daemon.home, '.nope')
  const input = page.getByTestId('add-project-path-input')
  await input.fill(hidden)
  await input.blur()
  await expect(page.getByTestId('add-project-submit')).toBeEnabled()
  await page.getByTestId('add-project-submit').click()

  const error = page.getByTestId('add-project-error')
  await expect(error).toBeVisible()
  await expect(error).toHaveText("That folder doesn't exist on this host.")
  // Nothing raw survives: no RPC/package label, no `stat`, no duplicated path echo.
  await expect(error).not.toContainText('workspace.create')
  await expect(error).not.toContainText('stat ')
  await expect(error).not.toContainText('workspace path')
  await expect(error).not.toContainText('no such file or directory')

  // The dialog stays usable with the typed path kept, ready to fix and retry.
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
  await expect(input).toHaveValue(hidden)
})
