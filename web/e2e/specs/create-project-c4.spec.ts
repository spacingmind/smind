import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test } from '../fixtures/test'

// C4 (docs/plans/completed/create-project-c4.md): the Add project dialog's "Clone from Git" GitHub repository
// picker (UC-C4-01) over a mocked forge.repos transport. Everything else hits the real daemon; no live GitHub
// calls or git clones run. Frames are written only when C4_FRAMES_DIR is set.

type ForgeReposMode = 'list' | 'loading' | 'unauth' | 'forbidden' | 'ratelimit'

async function mockForgeReposTransport(page: Page) {
  let mode: ForgeReposMode = 'list'
  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    server.onMessage((m) => ws.send(m))
    ws.onMessage((m) => {
      let msg: { id?: string | number; method?: string; params?: { query?: string; cursor?: string } }
      try {
        msg = JSON.parse(String(m))
      } catch {
        return server.send(String(m))
      }
      if (msg.method === 'forge.repos') {
        // Hold the request open deterministically so loading frames need no sleep.
        if (mode === 'loading') return
        if (mode === 'forbidden') {
          return ws.send(JSON.stringify({
            id: msg.id,
            error: { code: 'forge_forbidden', message: 'GitHub denied access (HTTP 403). Check repository permissions.' },
          }))
        }
        if (mode === 'unauth') {
          return ws.send(JSON.stringify({
            id: msg.id,
            error: { code: 'forge_unauthenticated', message: "GitHub isn't signed in on the daemon host." },
          }))
        }
        if (mode === 'ratelimit') {
          const retryAt = new Date(Date.now() + 10 * 60_000).toISOString()
          return ws.send(JSON.stringify({
            id: msg.id,
            error: {
              code: 'forge_rate_limited',
              message: 'GitHub is rate-limiting requests. Try again later.',
              data: { retryAt },
            },
          }))
        }
        const now = new Date().toISOString()
        const items = [
          {
            fullName: 'acme/smind',
            description: 'Multi-agent workspace daemon and desktop UI',
            private: true,
            defaultBranch: 'develop',
            cloneUrl: 'https://github.com/acme/smind.git',
            sshUrl: 'git@github.com:acme/smind.git',
            updatedAt: now,
          },
          {
            fullName: 'acme/design-tokens',
            description: 'Shared Astryx design tokens and primitives',
            private: false,
            defaultBranch: 'main',
            cloneUrl: 'https://github.com/acme/design-tokens.git',
            sshUrl: 'git@github.com:acme/design-tokens.git',
            updatedAt: now,
          },
        ]
        const q = (msg.params?.query ?? '').trim().toLowerCase()
        const filtered = q ? items.filter((r) => r.fullName.toLowerCase().includes(q) || r.description.toLowerCase().includes(q)) : items
        return ws.send(JSON.stringify({
          id: msg.id,
          result: { forge: 'github', items: filtered, hasMore: !q, nextCursor: !q ? 'cursor-page-2' : undefined },
        }))
      }
      server.send(String(m))
    })
  })
  return {
    setMode(next: ForgeReposMode) {
      mode = next
    },
  }
}

async function openCloneStep(app: App) {
  const { page } = app
  await app.openDrawer()
  if (app.narrow) {
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:new-workspace')))
  } else {
    await page.getByTestId('sidebar-footer-add-workspace').click()
  }
  await expect(page.getByTestId('add-project-dialog')).toBeVisible()
  await page.getByTestId('add-project-method-clone').click()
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
  const dir = process.env.C4_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await settled(page)
  await page.screenshot({ path: path.join(dir, `${state}-${testInfo.project.name}.png`) })
}

test('UC-C4-01 GitHub repo picker states: list, search, loading, empty, picked, unauthenticated, forbidden, rate-limited', async ({ app }, testInfo) => {
  const { page } = app
  const transport = await mockForgeReposTransport(page)
  await app.openApp()
  await openCloneStep(app)

  // 1. Picker list state (HTTPS default, private + public rows, Load more).
  await page.getByTestId('add-project-clone-github-toggle').click()
  await expect(page.getByTestId('github-repo-item')).toHaveCount(2)
  await expect(page.getByTestId('github-repo-load-more')).toBeVisible()
  await shot(page, testInfo, 'UC-C4-01-picker-list')

  // Search and empty results use the real debounce and query cache.
  await page.getByTestId('github-repo-search').fill('design')
  await expect(page.getByTestId('github-repo-item')).toHaveCount(1)
  await expect(page.getByTestId('github-repo-item')).toContainText('acme/design-tokens')
  await shot(page, testInfo, 'UC-C4-01-picker-search')
  await page.getByTestId('github-repo-search').fill('no-matching-repository')
  await expect(page.getByTestId('github-repo-empty')).toBeVisible()
  await shot(page, testInfo, 'UC-C4-01-picker-empty')

  transport.setMode('loading')
  await page.getByTestId('github-repo-search').fill('loading-check')
  await expect(page.getByTestId('github-repo-loading')).toBeVisible()
  await shot(page, testInfo, 'UC-C4-01-picker-loading')
  transport.setMode('list')
  await page.getByTestId('github-repo-search').fill('')
  await expect(page.getByTestId('github-repo-item')).toHaveCount(2)

  // 2. Picked state: picking a repo fills URL (HTTPS) and folder name, and closes the picker.
  await page.getByTestId('github-repo-item').first().click()
  await expect(page.getByTestId('add-project-clone-url-input')).toHaveValue('https://github.com/acme/smind.git')
  await expect(page.getByTestId('add-project-clone-name-input')).toHaveValue('smind')
  await shot(page, testInfo, 'UC-C4-01-picker-picked')

  // 3. Unauthenticated state (search a fresh query to bypass cache and trigger unauth error).
  transport.setMode('unauth')
  await page.getByTestId('add-project-clone-github-toggle').click()
  await page.getByTestId('github-repo-search').fill('unauth-check')
  await expect(page.getByTestId('github-repo-settings-link')).toBeVisible()
  await expect(page.getByTestId('github-repo-list')).toContainText("GitHub isn't signed in on this server.")
  await expect(page.getByTestId('add-project-host-chip')).toContainText('This server')
  await expect(page.getByTestId('add-project-clone-url-input')).toBeEnabled()
  await shot(page, testInfo, 'UC-C4-01-picker-unauth')

  transport.setMode('forbidden')
  await page.getByTestId('github-repo-search').fill('forbidden-check')
  await expect(page.getByTestId('github-repo-error')).toContainText('403')
  await expect(page.getByTestId('github-repo-retry')).toBeEnabled()
  await shot(page, testInfo, 'UC-C4-01-picker-forbidden')

  // 4. Rate-limited state (fresh query triggers 429 error with disabled retry).
  transport.setMode('ratelimit')
  await page.getByTestId('github-repo-search').fill('ratelimit-check')
  await expect(page.getByTestId('github-repo-error')).toContainText('rate-limiting')
  await expect(page.getByTestId('github-repo-retry')).toBeDisabled()
  await shot(page, testInfo, 'UC-C4-01-picker-ratelimit')
})
