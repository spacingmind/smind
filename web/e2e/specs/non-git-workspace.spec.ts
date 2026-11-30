import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { startDaemon } from '../fixtures/daemon'
import { openRpc, until, type Rpc } from '../fixtures/rpc'
import { type App, expect, test as seededTest, waitForRpc } from '../fixtures/test'

// ADR-0063 refuses workspace paths under SMIND_HOME, including the shared fixture's seeded
// git repos. Use the same real daemon without that unrelated seed and sibling temp folders.
const test = seededTest.extend<{ plainFolder: string }>({
  daemon: [async ({}, use) => {
    const daemon = await startDaemon()
    try {
      await use(daemon)
    } finally {
      await daemon.stop()
    }
  }, { scope: 'worker', timeout: 120_000 }],
  plainFolder: async ({ daemon }, use) => {
    const dir = fs.mkdtempSync(path.join(path.dirname(daemon.home), 'smind-e2e-plain-'))
    try {
      fs.writeFileSync(path.join(dir, 'README.md'), '# A folder without git\n')
      fs.writeFileSync(path.join(dir, 'notes.txt'), 'Keep these notes.\n')
      expect(fs.existsSync(path.join(dir, '.git'))).toBe(false)
      await use(dir)
    } finally {
      fs.rmSync(dir, { recursive: true, force: true })
    }
  },
})

async function frame(page: Page, info: TestInfo, state: string) {
  const dir = process.env.NONGIT_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await page.evaluate(() => Promise.all(document.getAnimations()
    .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
    .map((a) => a.finished.catch(() => undefined))))
  await page.screenshot({ path: path.join(dir, `${info.project.name}-${state}.png`) })
}

async function openTask(app: App, rpc: Rpc, workspaceId: number, task: { ID: number; Title: string }) {
  const chat = (await rpc.call('chat.list', { taskId: task.ID }))[0]
  await app.openApp(`#/workspace/${workspaceId}/task/${task.ID}/chat/${chat.ID}`)
  await expect(app.page.getByTestId('app-header-title')).toHaveText(task.Title)
  await expect(app.page.locator('[aria-label="Prompt"]').first()).toBeVisible()
}

async function selectUat(page: Page) {
  const chip = page.getByTestId('composer-model-picker').first()
  if (!/uat/i.test(await chip.innerText())) {
    await chip.click()
    const back = page.getByTestId('model-picker-back')
    if (await back.isVisible()) await back.click()
    await page.getByTestId('model-provider-uat').click()
    await page.getByTestId('model-row-uat:').click()
    await page.keyboard.press('Escape')
    await expect(page.getByTestId('model-picker-popover').or(page.getByTestId('model-picker-sheet')).first()).toBeHidden()
  }
  await expect(chip).toHaveText(/uat/i)
}

test('NG-01 a folder without git can be added and a task opens in it', async ({ app, plainFolder: dir }, info) => {
  const { page } = app
    await app.openApp()
    if (app.narrow) {
      // No workspace exists yet, so the narrow app has no drawer content; use the same dialog
      // entry event as create-project-c1 directly.
      await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
    } else {
      await app.openDrawer()
      await page.getByTestId('sidebar-footer-add-workspace').click()
    }
    await expect(page.getByTestId('add-project-dialog')).toBeVisible()
    await page.getByTestId('add-project-path-input').fill(dir)
    await page.getByTestId('add-project-path-input').blur()
    await expect(page.getByTestId('add-project-notice-no-git')).toBeVisible()
    await expect(page.getByTestId('add-project-notice-no-git')).toContainText("This folder isn't a git repository.")
    await frame(page, info, 'notice')
    await page.getByTestId('add-project-submit').click()
    await expect(page.getByTestId('add-project-done')).toContainText(`${path.basename(dir)} is ready.`)
    await page.getByTestId('add-project-start-task').click()
    const title = 'Organize my folder'
    await page.getByTestId('dialog-new-task-title-input').fill(title)
    const created = waitForRpc(page, 'task.create')
    await page.getByTestId('dialog-new-task-submit').click()
    const response = await created
    expect(response.error).toBeUndefined()
    const task = response.result as { ID: number; WorktreePath: string }
    expect(fs.realpathSync(task.WorktreePath)).toBe(fs.realpathSync(dir))
    await expect(page.getByTestId('app-header-title')).toHaveText(title)
    const NOTICE = "Runs directly in your folder. Changes can't be undone yet."
    // Wide screens show the notice in the header; narrow ones keep it in the task card (the header has no room).
    const wide = (page.viewportSize()?.width ?? 0) >= 768
    if (wide) {
      await expect(page.getByTestId('in-place-notice')).toBeVisible()
      await expect(page.getByTestId('in-place-notice')).toHaveText(NOTICE)
    }
    await expect(page.getByTestId('workspace-tab-chat')).toBeVisible()
    // Branch metadata lives in the hover card: mount it before asserting absence.
    await page.getByTestId('app-header-title').hover()
    await expect(page.getByTestId('in-place-notice-card')).toHaveText(NOTICE)
    await expect(page.getByTestId('app-header-task-card')).toBeVisible()
    for (const id of ['app-header-task-branch', 'pr-chip', 'commit-bar', 'commit-button', 'workspace-tab-diff', 'composer-diff-stat']) {
      await expect(page.getByTestId(id)).toHaveCount(0)
    }
    await page.keyboard.press('Escape')
    await page.locator('[aria-label="Prompt"]').first().focus()
    await expect(page.getByTestId('app-header-task-card')).toBeHidden()
    await frame(page, info, 'task')
    expect(fs.existsSync(path.join(dir, '.git'))).toBe(false)
})

test('NG-02 nothing is deleted when the task is archived', async ({ app, plainFolder: dir }) => {
  const keep = path.join(dir, 'precious.txt')
  fs.writeFileSync(keep, 'This file must survive archiving.\n')
  const rpc = await openRpc(app.daemon.url)
  try {
    const workspace = await rpc.call('workspace.create', { path: dir, title: 'Archive folder' })
    const task = await rpc.call('task.create', { workspaceId: workspace.ID, title: 'Keep my files' })
    expect(fs.realpathSync(task.WorktreePath)).toBe(fs.realpathSync(dir))
    await openTask(app, rpc, workspace.ID, task)
    await app.page.getByTestId('app-header-task-menu').click()
    await app.page.getByTestId('app-header-archive').click()
    const archived = waitForRpc(app.page, 'task.archive')
    await app.page.getByTestId('dialog-archive-task-confirm').click()
    expect((await archived).error).toBeUndefined()
    await expect.poll(async () => (await rpc.call('task.get', { id: task.ID })).ArchivedAt).toBeTruthy()
    await app.openDrawer()
    const section = app.page.locator(`[data-testid="sidebar-archived"][data-workspace-id="${workspace.ID}"]`)
    await section.getByTestId('sidebar-archived-header').click()
    await expect(section.getByTestId('archived-task-title')).toHaveText(task.Title)
    expect(fs.statSync(dir).isDirectory()).toBe(true)
    expect(fs.readFileSync(keep, 'utf8')).toBe('This file must survive archiving.\n')
    expect(fs.readFileSync(path.join(dir, 'README.md'), 'utf8')).toBe('# A folder without git\n')
    expect(fs.readFileSync(path.join(dir, 'notes.txt'), 'utf8')).toBe('Keep these notes.\n')
  } finally {
    rpc.close()
  }
})

test('NG-03 a second task in the same folder waits and says why', async ({ app, plainFolder: dir }, info) => {
  const { page } = app
  const rpc = await openRpc(app.daemon.url)
  let runA: string | undefined
  try {
    const workspace = await rpc.call('workspace.create', { path: dir, title: 'Shared folder' })
    const a = await rpc.call('task.create', { workspaceId: workspace.ID, title: 'Organize files' })
    const b = await rpc.call('task.create', { workspaceId: workspace.ID, title: 'Review notes' })
    for (const task of [a, b]) expect(fs.realpathSync(task.WorktreePath)).toBe(fs.realpathSync(dir))
    fs.writeFileSync(path.join(dir, 'scenario'), 'hang\n')
    await openTask(app, rpc, workspace.ID, a)
    await selectUat(page)
    runA = (await rpc.call('run.start', { taskId: a.ID, provider: 'uat', prompt: 'Hold this folder' })).runId
    await expect(page.getByTestId('chat-stop-button')).toBeVisible()
    await expect(page.getByTestId('run-log-column')).toContainText('Working on it...')
    await openTask(app, rpc, workspace.ID, b)
    await selectUat(page)
    const prompt = 'Review these notes after Organize files finishes'
    await page.locator('[aria-label="Prompt"]').first().fill(prompt)
    const queued = waitForRpc(page, 'run.start')
    await page.getByTestId('chat-send-button').click()
    const response = await queued
    expect(response.error).toBeUndefined()
    expect(response.result).toMatchObject({ queued: true })
    await expect(page.getByTestId('composer-queued-item')).toContainText(prompt)
    await expect(page.getByTestId('queue-waiting-for')).toHaveText(`Waiting for ${a.Title}, which is using this folder.`)
    expect(await rpc.call('run.list', { taskId: b.ID })).toHaveLength(0)
    await frame(page, info, 'waiting')
    // The fake agent reads the shared scenario on each prompt; A has already entered hang.
    fs.writeFileSync(path.join(dir, 'scenario'), 'default\n')
    await rpc.call('run.stop', { runId: runA })
    runA = undefined
    const started = await until(async () => (await rpc.call('run.list', { taskId: b.ID }))[0], 'B starts after A stops')
    expect(started.prompt ?? started.Prompt).toBe(prompt)
    await expect(page.getByTestId('queue-waiting-for')).toHaveCount(0)
    await expect(page.getByTestId('composer-queued-item')).toHaveCount(0)
    await expect(page.getByTestId('run-log-column')).toContainText('retry backoff')
  } finally {
    if (runA) await rpc.call('run.stop', { runId: runA })
    rpc.close()
  }
})
