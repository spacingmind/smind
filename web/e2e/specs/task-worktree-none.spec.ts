import fs from 'node:fs'
import path from 'node:path'
import { expect, test, waitForRpc } from '../fixtures/test'
import { openRpc } from '../fixtures/rpc'

// Real daemon and browser: task creation must create scratch, never a checkout.
test('scratch task option, notice and archive', async ({ app }, info) => {
  const { page, daemon } = app
  const title = `coordination-${info.project.name}`
  await app.openApp()
  await app.openTask('idle-done')
  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()
  await page.getByTestId('dialog-new-task-title-input').fill(title)
  const option = page.getByTestId('dialog-new-task-no-worktree')
  await expect(option).not.toBeChecked()
  await option.check()
  await expect(page.getByTestId('start-from')).toHaveCount(0)
  const frames = process.env.WORKTREE_NONE_FRAMES_DIR
  if (frames) {
    fs.mkdirSync(frames, { recursive: true })
    await page.screenshot({ path: path.join(frames, `new-task-${info.project.name}.png`) })
  }
  const created = waitForRpc(page, 'task.create')
  await page.getByTestId('dialog-new-task-submit').click()
  const response = await created
  expect(response.error).toBeUndefined()
  const task = response.result as { ID: number; Branch: string | null; worktreeMode: string; WorktreePath: string }
  expect(task.worktreeMode).toBe('none')
  expect(task.Branch).toBeNull()
  expect(task.WorktreePath).toContain(`${path.sep}scratch${path.sep}`)
  expect(fs.readdirSync(task.WorktreePath)).toEqual([])
  await app.openTask(title)
  await expect(page.getByTestId('app-header-task-branch')).toHaveCount(0)
  await expect(page.getByTestId('pr-chip')).toHaveCount(0)
  await expect(page.getByTestId(app.narrow ? 'no-worktree-notice' : 'in-place-notice')).toContainText('No worktree: this task does not change the repo.')
  await expect(page.getByRole('button', { name: 'Open Diff', exact: true })).toHaveCount(0)
  if (frames) await page.screenshot({ path: path.join(frames, `task-${info.project.name}.png`) })
  const rpc = await openRpc(daemon.url)
  try {
    await rpc.call('task.archive', { taskId: task.ID })
    expect(fs.existsSync(task.WorktreePath)).toBe(false)
    expect(fs.existsSync(daemon.repos.alpha)).toBe(true)
  } finally { rpc.close() }
})
