import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test } from '../fixtures/test'
import { openRpc } from '../fixtures/rpc'

// C2 (docs/plans/active/create-project-c2.md): the Add project dialog's "New project" method on the real daemon the
// harness starts. Every case drives the dialog the way a person reaches it -- the sidebar footer's "Add workspace"
// button at desktop sizes, the `smind:new-workspace` window event at 390 where the sidebar is a closed sheet, then the
// New project card -- and reads the daemon's own state back over a second WebSocket (the way the fixtures' seed talks
// to it) where the assertion is about the daemon, not the DOM. Frames only when C2_FRAMES_DIR is set.

const GIT_ENV = { ...process.env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_SYSTEM: '/dev/null', GIT_CONFIG_NOSYSTEM: '1' }

/** Opens the dialog the way a person does, then picks the New project method (C2). */
async function openNewProjectStep(app: App) {
  const { page } = app
  await app.openDrawer()
  if (app.narrow) {
    // At 390 the sidebar is a closed sheet; every entry point lands on this same event.
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-footer-add-workspace').click()
  }
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
  await page.getByTestId('add-project-method-new').click()
  await expect(page.getByTestId('add-project-method-new')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('add-project-method-open')).toHaveAttribute('aria-pressed', 'false')
}

async function settled(page: Page) {
  await page.evaluate(() =>
    Promise.all(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  )
}

async function shot(page: Page, testInfo: TestInfo, name: string) {
  const dir = process.env.C2_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await settled(page)
  await page.screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`) })
}

interface WorkspaceRow {
  ID: number
  Path: string
  Title: string
  vcs: string
}

/** The daemon's own workspace list, over a second WebSocket (fixtures/rpc.ts, the seed's transport). */
async function daemonWorkspaces(url: string): Promise<WorkspaceRow[]> {
  const rpc = await openRpc(url)
  try {
    return await rpc.call<WorkspaceRow[]>('workspace.list')
  } finally {
    rpc.close()
  }
}

test('UC-C2-01 a new project with git is created, committed and registered', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const name = 'fresh-project'
  const dir = path.join(daemon.home, name)
  await app.openApp()
  await openNewProjectStep(app)

  // The git checkbox is on by default (ADR-0063 choice 7): the default submit is the git repo.
  await expect(page.getByTestId('add-project-new-git-toggle')).toHaveAttribute('aria-checked', 'true')
  await page.getByTestId('add-project-new-parent-input').fill(daemon.home)
  await page.getByTestId('add-project-new-name-input').fill(name)
  await shot(page, testInfo, 'UC-C2-01-form')

  await page.getByTestId('add-project-submit').click()
  await expect(page.getByTestId('add-project-done')).toContainText(`${name} is ready.`)
  await shot(page, testInfo, 'UC-C2-01-done')

  // The folder exists on disk as a git repository with an initial commit (not just an empty .git).
  expect(fs.statSync(dir).isDirectory()).toBe(true)
  expect(fs.existsSync(path.join(dir, '.git'))).toBe(true)
  execFileSync('git', ['-C', dir, 'rev-parse', '--verify', 'HEAD'], { env: GIT_ENV })

  // The daemon registered it as a git workspace (realpath-resolved on disk).
  const realDir = fs.realpathSync(dir)
  const made = (await daemonWorkspaces(daemon.url)).find((w) => w.Path === realDir)
  expect(made).toMatchObject({ Title: name, vcs: 'git' })

  // The done state offers Start a task, and it opens the New task dialog for the new project.
  await page.getByTestId('add-project-start-task').click()
  const newTask = page.getByRole('dialog', { name: 'New task' })
  await expect(newTask).toBeVisible()
  await expect(newTask).toContainText(`A task worktree in ${name}.`)
  await expect(page.getByTestId('add-project-dialog')).toHaveCount(0)
  await page.getByTestId('dialog-new-task-cancel').click()
  await expect(page.getByTestId('dialog-new-task-title-input')).toHaveCount(0)
})

test('UC-C2-02 a new project without git is a plain folder', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const name = 'plain-project'
  const dir = path.join(daemon.home, name)
  await app.openApp()
  await openNewProjectStep(app)

  await page.getByTestId('add-project-new-git-toggle').click()
  await expect(page.getByTestId('add-project-new-git-toggle')).toHaveAttribute('aria-checked', 'false')
  await page.getByTestId('add-project-new-parent-input').fill(daemon.home)
  await page.getByTestId('add-project-new-name-input').fill(name)
  await shot(page, testInfo, 'UC-C2-02-form')

  await page.getByTestId('add-project-submit').click()
  await expect(page.getByTestId('add-project-done')).toContainText(`${name} is ready.`)
  await shot(page, testInfo, 'UC-C2-02-done')

  // The folder exists without .git: a valid workspace whose tasks run in it directly (ADR-0063).
  expect(fs.statSync(dir).isDirectory()).toBe(true)
  expect(fs.existsSync(path.join(dir, '.git'))).toBe(false)
  const realDir = fs.realpathSync(dir)
  const made = (await daemonWorkspaces(daemon.url)).find((w) => w.Path === realDir)
  expect(made).toMatchObject({ Title: name, vcs: 'none' })
})

test('UC-C2-03 an existing folder name is refused inline and the form stays', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const name = 'taken-project'
  const dir = path.join(daemon.home, name)
  fs.mkdirSync(dir, { recursive: true })
  await app.openApp()
  await openNewProjectStep(app)

  await page.getByTestId('add-project-new-parent-input').fill(daemon.home)
  await page.getByTestId('add-project-new-name-input').fill(name)
  await page.getByTestId('add-project-submit').click()

  // The daemon's refusal is one sentence in the form's error row (no method or package label).
  const error = page.getByTestId('add-project-error')
  await expect(error).toBeVisible()
  await expect(error).toContainText(/exist/i)
  await expect(error).not.toContainText('workspace.create')
  await shot(page, testInfo, 'UC-C2-03-error')

  // The dialog stays open with the parent, the name and the git choice kept, ready to fix and retry.
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
  await expect(page.getByTestId('add-project-new-parent-input')).toHaveValue(daemon.home)
  await expect(page.getByTestId('add-project-new-name-input')).toHaveValue(name)
  await expect(page.getByTestId('add-project-new-git-toggle')).toHaveAttribute('aria-checked', 'true')

  // Nothing was registered for the refused target.
  const realDir = fs.realpathSync(dir)
  expect((await daemonWorkspaces(daemon.url)).filter((w) => w.Path === realDir || w.Path === dir)).toHaveLength(0)
})
