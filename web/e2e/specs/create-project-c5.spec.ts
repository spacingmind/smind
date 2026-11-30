import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test } from '../fixtures/test'
import { openRpc } from '../fixtures/rpc'

// C5 (docs/plans/active/create-project-c5.md): the Add project dialog's "From a past session" method, as
// one browser journey (UC-C5-01) over a mocked scan. The daemon the harness starts is real -- the dialog's
// other reads, the host step and workspace.create all reach it -- but session.projects is answered from the
// test seam, so no ~/.claude or ~/.codex is ever read (and the daemon in this branch has no scan yet: the
// seam is what exercises the UI against the C2/C3 daemon, exactly as C3 mocked workspace.clone). The journey
// walks the five settled states the spec's frames call for -- list, search, error, empty, done -- in
// whatever project (light/dark, 1280/390) the config runs it in; frames are written only when
// C5_FRAMES_DIR is set.

/** One session.projects row, the wire shape of lib/types.ts's SessionProject. */
interface SessionProjectRow {
  path: string
  lastUsedAt: string
  sessions: number
  providers: string[]
  exists: boolean
  alreadyWorkspace: boolean
}

/** The mocked scan the journey drives the dialog with: the rows to list, or the error to fail with. */
interface SessionScan {
  answer: SessionProjectRow[] | { error: string }
}

/**
 * Intercepts the page's /ws connection: everything is proxied to the real daemon except session.projects,
 * which is answered locally from the mutable `answer` (rows, or an error) -- the scan never reaches the
 * daemon, so it never touches the home directories it would read.
 */
async function mockSessionScan(page: Page): Promise<SessionScan> {
  const state: SessionScan = { answer: [] }
  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    server.onMessage((m) => ws.send(m))
    ws.onMessage((m) => {
      let msg: { id?: string | number; method?: string }
      try {
        msg = JSON.parse(String(m))
      } catch {
        return server.send(String(m))
      }
      if (msg.method === 'session.projects') {
        const answer = state.answer
        if ('error' in answer) ws.send(JSON.stringify({ id: msg.id, error: { message: answer.error } }))
        else ws.send(JSON.stringify({ id: msg.id, result: answer }))
        return
      }
      server.send(String(m))
    })
  })
  return state
}

/** Opens the dialog the way a person does: the sidebar footer at desktop sizes, the window event at 390. */
async function openDialog(app: App) {
  const { page } = app
  await app.openDrawer()
  if (app.narrow) {
    // At 390 the sidebar is a closed sheet; every entry point lands on this same event.
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-footer-add-workspace').click()
  }
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
}

/** Picks the From a past session method (C5) and waits for the mocked scan to land. */
async function openSessionStep(app: App) {
  const { page } = app
  await page.getByTestId('add-project-method-session').click()
  await expect(page.getByTestId('add-project-method-session')).toHaveAttribute('aria-pressed', 'true')
}

/** Re-asks the scan the way the dialog does: another method, then back to this one. */
async function rescan(app: App) {
  const { page } = app
  await page.getByTestId('add-project-method-open').click()
  await page.getByTestId('add-project-method-session').click()
}

interface WorkspaceRow {
  ID: number
  Path: string
  Title: string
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
  const dir = process.env.C5_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await settled(page)
  await page.screenshot({ path: path.join(dir, `${state}-${testInfo.project.name}.png`) })
}

test('UC-C5-01 the past-session list: search, error, empty, and the one-click add', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const scan = await mockSessionScan(page)
  // A folder inside the daemon's own temp home, so the real workspace.create has something to register.
  const folder = path.join(daemon.home, 'past-repo')
  fs.mkdirSync(folder, { recursive: true })
  const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
  const rows: SessionProjectRow[] = [
    { path: folder, lastUsedAt: ago(2 * 3_600_000), sessions: 3, providers: ['claude-native', 'codex-native'], exists: true, alreadyWorkspace: false },
    { path: path.join(daemon.home, 'gone-repo'), lastUsedAt: ago(5 * 60_000), sessions: 1, providers: ['codex-native'], exists: false, alreadyWorkspace: false },
    { path: daemon.repos.beta, lastUsedAt: ago(3 * 24 * 3_600_000), sessions: 7, providers: ['claude-native'], exists: true, alreadyWorkspace: true },
    { path: path.join(daemon.home, 'gone-registered'), lastUsedAt: ago(8 * 3_600_000), sessions: 2, providers: ['claude-native'], exists: false, alreadyWorkspace: true },
  ]
  scan.answer = rows

  await app.openApp()
  await openDialog(app)
  await openSessionStep(app)

  // List: the rows carry the folder, its path, the session count and the age; a folder that is gone
  // from disk says so and cannot be picked, and a registered workspace offers Open instead of Add.
  const row0 = page.getByTestId('add-project-session-row-0')
  await expect(page.getByTestId('add-project-session-list')).toBeVisible()
  await expect(row0).toContainText('past-repo')
  await expect(row0).toContainText(folder)
  await expect(row0).toContainText('3 sessions')
  await expect(row0).toContainText('2h ago')
  await expect(row0.getByTestId('add-project-session-providers')).toBeVisible()
  const gone = page.getByTestId('add-project-session-row-1')
  await expect(gone).toHaveAttribute('aria-disabled', 'true')
  await expect(gone).toContainText('Not found')
  await expect(gone).toContainText('1 session')
  // A missing folder the daemon still has registered is disabled the same way:
  // no Open, even though alreadyWorkspace is true (the plan's decision 1).
  const goneRegistered = page.getByTestId('add-project-session-row-3')
  await expect(goneRegistered).toHaveAttribute('aria-disabled', 'true')
  await expect(goneRegistered).toContainText('Not found')
  await expect(goneRegistered).not.toContainText('Open')
  await expect(goneRegistered).toContainText('2 sessions')
  const beta = page.getByTestId('add-project-session-row-2')
  await expect(beta).toContainText('Open')
  await expect(beta).toContainText(daemon.repos.beta)
  await shot(page, testInfo, 'UC-C5-01-list')

  // Search: the filter matches the folder's name, its path or a provider, and a needle nothing
  // matches is the empty state, not a blank list.
  const search = page.getByTestId('add-project-session-search')
  await expect(search).toHaveAttribute('placeholder', 'Filter folders…')
  await search.fill('past')
  await expect(page.getByTestId('add-project-session-row-0')).toContainText('past-repo')
  await expect(page.getByTestId('add-project-session-row-1')).toHaveCount(0)
  await search.fill('beta')
  await expect(page.getByTestId('add-project-session-row-0')).toContainText('Open')
  await search.fill('zzz')
  await expect(page.getByTestId('add-project-session-list')).toHaveCount(0)
  await expect(page.getByTestId('add-project-session-empty')).toContainText('No matching folders.')
  await shot(page, testInfo, 'UC-C5-01-search')

  // Error: a failed scan is one sentence with a retry, and the retry rescans.
  scan.answer = { error: 'session.projects: session: could not read ~/.claude' }
  await rescan(app)
  await expect(page.getByTestId('add-project-session-error')).toContainText('Could not read ~/.claude.')
  await shot(page, testInfo, 'UC-C5-01-error')
  scan.answer = rows
  await page.getByTestId('add-project-session-retry').click()
  await expect(page.getByTestId('add-project-session-list')).toBeVisible()

  // Empty: a host with no past sessions says so, naming the host.
  scan.answer = []
  await rescan(app)
  await expect(page.getByTestId('add-project-session-empty')).toContainText('No past coding sessions found on This server.')
  await shot(page, testInfo, 'UC-C5-01-empty')

  // Done (open): one click on the already-registered beta opens it -- find-or-switch, no create.
  scan.answer = rows
  await rescan(app)
  await page.getByTestId('add-project-session-row-2').click()
  await expect(page.getByTestId('add-project-done')).toContainText('beta is already a project.')
  await shot(page, testInfo, 'UC-C5-01-done-open')

  // Done (create): one click on the real folder, and the real daemon registers it.
  await page.getByTestId('add-project-done-close').click()
  await expect(page.getByTestId('add-project-dialog')).toHaveCount(0)
  await openDialog(app)
  await openSessionStep(app)
  await page.getByTestId('add-project-session-row-0').click()
  await expect(page.getByTestId('add-project-done')).toContainText('past-repo is ready.')
  await shot(page, testInfo, 'UC-C5-01-done')

  // The daemon really has it: one workspace on that path, and beta was never duplicated.
  const made = (await daemonWorkspaces(daemon.url)).filter((w) => w.Path === folder)
  expect(made).toHaveLength(1)
  expect((await daemonWorkspaces(daemon.url)).filter((w) => w.Path === daemon.repos.beta)).toHaveLength(1)
})
