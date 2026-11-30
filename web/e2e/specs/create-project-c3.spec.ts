import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test } from '../fixtures/test'

// C3 (docs/plans/active/create-project-c3.md): the Add project dialog's "Clone from Git" method, as one
// browser journey (UC-C3-01) over a mocked clone transport. The daemon the harness starts is real -- the
// dialog's reads, the host step and everything else the app does reach it -- but workspace.clone,
// workspace.clone.cancel and the three workspace.clone.* event topics are answered from the test seam, so
// no clone ever runs, no git is spawned and no network is touched: the C3 UI is exercised against the C2
// daemon this branch still has. The journey walks the five settled states the spec's frames call for --
// form, progress, error, cancel, done -- in whatever project (light/dark, 1280/390) the config runs it in;
// frames are written only when C3_FRAMES_DIR is set.

/** The daemon's workspace row shape, as the done event carries it (the dialog reads Title for the done sentence and records Path as a recent). */
interface WorkspaceRow {
  ID: number
  Path: string
  Title: string
  vcs: string
}

/** The mocked clone transport the journey drives the dialog with. */
interface CloneTransport {
  /** What the next workspace.clone.cancel answers. */
  cancelReply: { cancelled: boolean }
  /** Pushes one progress event for the operation the mocked start answered. */
  progress(output: string): void
  /** Ends the held operation: a done event carrying the workspace, or a failed one carrying the error. */
  end(outcome: { workspace?: WorkspaceRow; error?: string }): void
}

/**
 * Intercepts the page's /ws connection: everything is proxied to the real daemon except the clone's own
 * calls, which are answered locally (the start with the operation id, plus one progress event), and its
 * event subscription, which is acknowledged here so the daemon is never asked for topics it does not know.
 * The mock pushes the clone's events itself, in the ADR-0005 notification shape the client parses.
 */
async function mockCloneTransport(page: Page): Promise<CloneTransport> {
  const cancelReply = { cancelled: true }
  const state = { socket: null as null | { send: (m: string) => void }, seq: 0, opSeq: 0, opId: 'c3-op-1' }
  const notify = (topic: string, payload: unknown) => {
    state.seq += 1
    // The seq is off the daemon's own scale: the client never validates it, this seam only orders its own pushes.
    state.socket?.send(JSON.stringify({ event: { topic, seq: 1_000_000 + state.seq, payload } }))
  }
  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    server.onMessage((m) => ws.send(m))
    state.socket = ws
    ws.onMessage((m) => {
      let msg: { id?: string | number; method?: string; params?: { id?: string; topics?: string[] } }
      try {
        msg = JSON.parse(String(m))
      } catch {
        return server.send(String(m))
      }
      if (msg.method === 'events.subscribe' && msg.params?.topics?.includes('workspace.clone.progress')) {
        return ws.send(JSON.stringify({ id: msg.id, result: { topics: msg.params.topics } }))
      }
      if (msg.method === 'workspace.clone') {
        state.opSeq += 1
        state.opId = `c3-op-${state.opSeq}`
        ws.send(JSON.stringify({ id: msg.id, result: { id: state.opId } }))
        notify('workspace.clone.progress', { id: state.opId, output: 'remote: Enumerating objects: 12, done.\n' })
        return
      }
      if (msg.method === 'workspace.clone.cancel') {
        ws.send(JSON.stringify({ id: msg.id, result: cancelReply }))
        if (cancelReply.cancelled) {
          notify('workspace.clone.failed', { id: msg.params?.id ?? state.opId, error: 'Clone cancelled.', cancelled: true })
        }
        return
      }
      server.send(String(m))
    })
  })
  return {
    cancelReply,
    progress: (output) => notify('workspace.clone.progress', { id: state.opId, output }),
    end: ({ workspace, error }) => {
      if (workspace) notify('workspace.clone.done', { id: state.opId, workspace })
      else notify('workspace.clone.failed', { id: state.opId, error })
    },
  }
}

/** Opens the dialog the way a person does, then picks the Clone from Git method (C3). */
async function openCloneStep(app: App) {
  const { page } = app
  await app.openDrawer()
  if (app.narrow) {
    // At 390 the sidebar is a closed sheet; every entry point lands on this same event.
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-footer-add-workspace').click()
  }
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
  await expect(page.getByTestId('add-project-host-chip')).toContainText('This server')
  await page.getByTestId('add-project-method-clone').click()
  await expect(page.getByTestId('add-project-method-clone')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('add-project-method-open')).toHaveAttribute('aria-pressed', 'false')
  await expect(page.getByTestId('add-project-clone-url-input')).toBeVisible()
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

async function shot(page: Page, testInfo: TestInfo, state: string) {
  const dir = process.env.C3_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await settled(page)
  await page.screenshot({ path: path.join(dir, `${state}-${testInfo.project.name}.png`) })
}

test('UC-C3-01 the clone flow over a mocked transport: form, progress, error, cancel, done', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const clone = await mockCloneTransport(page)
  await app.openApp()
  await openCloneStep(app)

  // The form: an owner/repo shorthand carries the https URL it stands for, and the folder name derives from it.
  await page.getByTestId('add-project-clone-url-input').fill('acme/widget')
  await expect(page.getByTestId('add-project-clone-url-hint')).toHaveText('Clones https://github.com/acme/widget.git')
  await page.getByTestId('add-project-clone-parent-input').fill(daemon.home)
  await expect(page.getByTestId('add-project-clone-name-input')).toHaveValue('widget')
  await shot(page, testInfo, 'UC-C3-01-form')

  // Progress: the mocked start answers with the id, git's output streams in and the pending state owns the footer.
  await page.getByTestId('add-project-submit').click()
  await expect(page.getByTestId('add-project-clone-progress')).toBeVisible()
  await expect(page.getByTestId('add-project-clone-progress-output')).toContainText('Enumerating objects')
  clone.progress('Receiving objects:  45% (10/22), 4.20 MiB | 1.20 MiB/s\r\n')
  await expect(page.getByTestId('add-project-clone-progress-output')).toContainText('Receiving objects')
  await expect(page.getByTestId('add-project-submit')).toHaveText('Cloning…')
  await expect(page.getByTestId('add-project-submit')).toBeDisabled()
  await shot(page, testInfo, 'UC-C3-01-progress')

  // Error: the daemon's redacted guidance points at git/gh on the current host, the fields stay, and no token field joins the form.
  clone.end({ error: 'Clone failed. Check the repository URL and sign in with git or gh on the daemon host.' })
  const error = page.getByTestId('add-project-error')
  await expect(error).toContainText('sign in with git or gh on this server')
  await expect(error).not.toContainText('daemon host')
  await expect(page.getByPlaceholder(/token|password/i)).toHaveCount(0)
  await expect(page.getByTestId('add-project-clone-progress')).toHaveCount(0)
  await expect(page.getByTestId('add-project-clone-url-input')).toHaveValue('acme/widget')
  await expect(page.getByTestId('add-project-clone-name-input')).toHaveValue('widget')
  await shot(page, testInfo, 'UC-C3-01-error')

  // Cancel: the retry starts again; Cancel stops it and the form stays with everything typed, ready to retry.
  await page.getByTestId('add-project-submit').click()
  await expect(page.getByTestId('add-project-clone-progress')).toBeVisible()
  await page.getByTestId('add-project-cancel').click()
  await expect(page.getByTestId('add-project-clone-progress')).toHaveCount(0)
  await expect(page.getByTestId('add-project-submit')).toHaveText('Clone project')
  await expect(page.getByTestId('add-project-submit')).toBeEnabled()
  await expect(page.getByTestId('add-project-clone-parent-input')).toHaveValue(daemon.home)
  await expect(page.getByTestId('add-project-error')).toHaveCount(0)
  await shot(page, testInfo, 'UC-C3-01-cancel')

  // Done: the terminal event carries the workspace, and the done state is C2's.
  await page.getByTestId('add-project-submit').click()
  await expect(page.getByTestId('add-project-clone-progress')).toBeVisible()
  clone.end({ workspace: { ID: 4242, Path: `${daemon.home}/widget`, Title: 'widget', vcs: 'git' } })
  await expect(page.getByTestId('add-project-done')).toContainText('widget is ready.')
  await expect(page.getByTestId('add-project-start-task')).toHaveText('Start a task')
  await shot(page, testInfo, 'UC-C3-01-done')
})
