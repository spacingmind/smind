import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { expect, test } from '../fixtures/test'

// Settings -> Providers rework (issue 1080). The real daemon answers; provider.list / account.list / provider.test
// are rewritten on the wire so every provider state is reachable. Frames are written only when PROV_FRAMES_DIR is set.
const OUT = process.env.PROV_FRAMES_DIR

type Scenario = {
  /** account.list answer; 'fail' fails the first call (then recovers when `recoverAfterRetry`). */
  accounts: 'mixed' | 'single' | 'none' | 'fail'
  /** provider.test answers by provider id. */
  tests?: Record<string, { ok: boolean; detail: string }>
  /** Extra provider.list rows and per-id patches. */
  extra?: Record<string, unknown>[]
  patch?: Record<string, Record<string, unknown>>
}

const NOW = '2026-12-01T00:00:00Z'
const COOLDOWN = new Date(Date.now() + 3 * 3600_000).toISOString()

const MIXED: Scenario = {
  accounts: 'mixed',
  tests: {
    'claude-native': { ok: true, detail: 'ok' },
    'codex-native': { ok: false, detail: 'codex is not signed in' },
    kimi: { ok: false, detail: 'no account configured' },
    opencode: { ok: false, detail: 'executable file not found in $PATH' },
    glm: { ok: false, detail: 'connection refused by 127.0.0.1:9' },
  },
  extra: [
    { id: 'claude-work', label: 'Claude Work', kind: 'cli', custom: true, extends: 'claude-native', credentialKind: undefined },
    { id: 'acme-recipe', label: 'Acme', kind: 'cli', custom: true, recipe: 'acme', unverified: true, vendor: 'generic' },
  ],
  patch: { 'goose': { cooldownUntil: COOLDOWN } },
}

async function stub(page: Page, scn: Scenario | null) {
  if (!scn) return
  let failed = false
  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    const calls = new Map<string, { m: string; p: any }>()
    ws.onMessage((raw) => {
      try {
        const msg = JSON.parse(String(raw))
        if (msg.id && msg.method) calls.set(msg.id, { m: msg.method, p: msg.params })
        if (scn.accounts === 'fail' && msg.method === 'account.list' && !failed) {
          failed = true
          ws.send(JSON.stringify({ id: msg.id, error: { code: -32000, message: 'account.list: database is locked' } }))
          return
        }
      } catch {}
      server.send(raw)
    })
    server.onMessage((raw) => {
      try {
        const msg = JSON.parse(String(raw))
        const req = msg.id ? calls.get(msg.id) : undefined
        if (req && msg.result !== undefined) {
          if (req.m === 'account.list') {
            const one = { id: 1, provider: 'anthropic', label: 'work@example.com', credentialType: 'oauth', createdAt: NOW, updatedAt: NOW, hasIdentity: true }
            msg.result =
              scn.accounts === 'single'
                ? [one]
                : scn.accounts === 'mixed'
                ? [
                    { id: 1, provider: 'anthropic', label: 'work@example.com', credentialType: 'oauth', createdAt: NOW, updatedAt: NOW, hasIdentity: true },
                    { id: 2, provider: 'anthropic', label: 'personal', credentialType: 'oauth', createdAt: NOW, updatedAt: NOW, hasIdentity: true },
                  ]
                : []
          }
          if (req.m === 'provider.list' && msg.result?.providers) {
            msg.result.providers = [
              ...msg.result.providers.map((p: any) => ({ ...p, ...(scn.patch?.[p.id] ?? {}) })),
              ...(scn.extra ?? []),
            ]
          }
          if (req.m === 'provider.test') {
            const id = String(req.p?.provider ?? req.p?.id ?? '')
            msg.result = scn.tests?.[id] ?? { ok: true, detail: 'ok' }
          }
        }
        ws.send(JSON.stringify(msg))
        return
      } catch {}
      ws.send(raw)
    })
  })
}

async function openProviders(app: any) {
  const page: Page = app.page
  await app.openApp()
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'providers' } })))
  await expect(page.getByTestId('settings-section-providers')).toBeVisible()
  await expect(page.getByTestId('providers-screen')).toBeVisible()
}

/** A tall window shows the whole list; done BEFORE a menu opens so its position is computed for the final size. */
async function grow(page: Page) {
  const vp = page.viewportSize()!
  const height = vp.width > 600 ? 1400 : 2000
  if (vp.height < height) await page.setViewportSize({ width: vp.width, height })
}

async function shot(page: Page, name: string, testInfo: TestInfo) {
  if (!OUT) return
  await grow(page)
  // Health answers in: no row may still read Checking, or two themes would capture different groupings.
  await expect(page.getByText('Checking…')).toHaveCount(0)
  // Settled: every running animation finished and two frames painted, so no mid-animation capture; scrolled to the top.
  await page.evaluate(async () => {
    await Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => undefined)))
    document.querySelectorAll('*').forEach((e) => { if (e.scrollTop) e.scrollTop = 0 })
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
  })
  fs.mkdirSync(OUT, { recursive: true })
  await page.screenshot({ path: path.join(OUT, `${name}-${testInfo.project.name}.png`) })
}

const noHorizontalScroll = (page: Page) =>
  page.evaluate(() => {
    const els = Array.from(document.querySelectorAll('[data-testid="settings-section-providers"], dialog[open]'))
    return els.every((e) => e.scrollWidth <= e.clientWidth + 1)
  })

test('PU-01 list shows names, summaries and no icon rail', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  const row = app.page.getByTestId('provider-list-row-claude-native')
  await expect(row).toContainText('Claude Code')
  await expect(app.page.getByTestId('provider-summary-claude-native')).not.toHaveText('')
  await expect(app.page.getByTestId('provider-nav')).toHaveCount(0)
  await expect(app.page.getByTestId('provider-group-attention')).toBeVisible()
  expect(await noHorizontalScroll(app.page)).toBe(true)
  await shot(app.page, '01-mixed-list', testInfo)
})

test('PU-02 not signed in: the banner action opens the API-key panel', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  await app.page.getByTestId('provider-list-row-kimi').click()
  await expect(app.page.getByTestId('provider-status-banner-kimi')).toContainText(/not signed in/i)
  await shot(app.page, '06-detail-not-signed-in', testInfo)
  await app.page.getByTestId('provider-status-action-kimi').click()
  const panel = app.page.getByTestId('connect-account-panel')
  await expect(panel).toBeVisible()
  await expect(panel.getByTestId('account-credential-input')).toBeVisible()
})

test('PU-03 search appears above eight providers and filters', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  const search = app.page.getByTestId('providers-search')
  await expect(search).toBeVisible()
  await search.fill('kimi')
  await expect(app.page.getByTestId('provider-list-row-kimi')).toBeVisible()
  await expect(app.page.getByTestId('provider-list-row-claude-native')).toHaveCount(0)
  await search.fill('zzzz-no-such')
  await expect(app.page.getByText('No providers match')).toBeVisible()
  await shot(app.page, '04-search-no-match', testInfo)
  await app.page.getByTestId('providers-search-clear').click()
  await expect(app.page.getByTestId('provider-list-row-claude-native')).toBeVisible()
})

test('PU-04 Add provider menu opens each panel as a dialog', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  const menu = app.page.getByTestId('providers-add-menu')
  if (OUT) await grow(app.page)
  await menu.click()
  await shot(app.page, '12-add-menu', testInfo)
  await app.page.getByTestId('providers-add-account').click()
  await expect(app.page.getByTestId('providers-dialog-account')).toBeVisible()
  await shot(app.page, '13-dialog-connect', testInfo)
  await app.page.keyboard.press('Escape')
  await expect(app.page.getByTestId('providers-dialog-account')).toHaveCount(0)
  await expect(app.page.getByTestId('settings-section-providers')).toBeVisible()
  await menu.click()
  await app.page.getByTestId('providers-add-instance').click()
  await expect(app.page.getByTestId('providers-dialog-instance')).toBeVisible()
  await shot(app.page, '14-dialog-instance', testInfo)
  await app.page.keyboard.press('Escape')
  await menu.click()
  await app.page.getByTestId('providers-add-recipe').click()
  await expect(app.page.getByTestId('providers-dialog-recipe')).toBeVisible()
  await shot(app.page, '15-dialog-recipe', testInfo)
  expect(await noHorizontalScroll(app.page)).toBe(true)
  await app.page.keyboard.press('Escape')
  await expect(app.page.getByTestId('providers-dialog-recipe')).toHaveCount(0)
})

test('PU-05 failed account.list shows Retry above the list and recovers', async ({ app }, testInfo) => {
  await stub(app.page, { ...MIXED, accounts: 'fail' })
  await openProviders(app)
  await expect(app.page.getByTestId('providers-load-error')).toContainText('database is locked')
  await expect(app.page.getByTestId('provider-list-row-claude-native')).toBeVisible()
  await shot(app.page, '03-error-list', testInfo)
  await app.page.getByTestId('providers-retry').click()
  await expect(app.page.getByTestId('providers-load-error')).toHaveCount(0)
})

test('PU-06 drill-down and back restores focus to the row', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  const row = app.page.getByTestId('provider-list-row-claude-native')
  await row.click()
  await expect(app.page.getByTestId('provider-detail')).toBeVisible()
  // The ready-detail frame is captured while the detail is open, before the back navigation below.
  await shot(app.page, '05-detail-ready', testInfo)
  // One back control (issue 1088): wide keeps the breadcrumb, narrow keeps the Settings header's back.
  if (app.narrow) {
    await expect(app.page.getByTestId('provider-detail-back')).toHaveCount(0)
    await expect(app.page.getByRole('navigation', { name: 'Breadcrumb' })).toHaveCount(0)
    await app.page.getByTestId('settings-detail-back').click()
  } else {
    await expect(app.page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('Claude Code')
    await app.page.getByTestId('provider-detail-back').click()
  }
  await expect(app.page.getByTestId('provider-list')).toBeVisible()
  await expect(app.page.getByTestId('provider-detail')).toHaveCount(0)
  await expect(row).toBeFocused()
  expect(await noHorizontalScroll(app.page)).toBe(true)
})

// Issue 1088's leftovers: logos where a provider has one, one status line on the detail, and the
// default-model select at the surrounding type size.
test('PU-11 detail polish: logos, one status line, select size', async ({ app }, testInfo) => {
  await stub(app.page, MIXED)
  await openProviders(app)

  // Logos: every family with a brand mark wears it in the list (SVG path). Goose, Antigravity, Oh My Pi and Mistral Vibe keep the initial.
  // Wait until every row has drawn its glyph: a one-shot read right after the screen opens can run before the
  // last rows render and read "none" (#1645).
  const ids = ['claude-native', 'codex-native', 'glm', 'kimi', 'opencode', 'copilot', 'cline', 'cursor', 'goose', 'antigravity', 'omp', 'mistral-vibe']
  for (const id of ids) {
    await expect(app.page.getByTestId(`provider-list-row-${id}`).getByTestId('provider-glyph').first(), `${id} glyph`).toBeAttached()
  }
  const logos = await app.page.evaluate(() => {
    const ids = ['claude-native', 'codex-native', 'glm', 'kimi', 'opencode', 'copilot', 'cline', 'cursor', 'goose', 'antigravity', 'omp', 'mistral-vibe']
    const out: Record<string, string> = {}
    for (const id of ids) {
      const row = document.querySelector(`[data-testid="provider-list-row-${id}"]`)
      const glyph = row?.querySelector('[data-testid="provider-glyph"]')
      out[id] = !glyph
        ? 'none'
        : glyph.tagName === 'svg'
          ? `svg:${(glyph.querySelector('path')?.getAttribute('d') ?? '').length}`
          : `chip:${glyph.textContent ?? ''}`
    }
    return out
  })
  for (const id of ['claude-native', 'codex-native', 'glm', 'kimi', 'opencode', 'copilot', 'cline', 'cursor']) {
    const value = logos[id] ?? ''
    expect(value, `${id} wears its logo`).toMatch(/^svg:\d+$/)
    // A real drawn path (OpenCode's double-rect mark is only 33 chars, so no higher threshold).
    expect(Number(value.slice(4)), `${id} logo path is a real drawn mark`).toBeGreaterThanOrEqual(20)
  }
  expect(logos['goose']).toBe('chip:G')
  expect(logos['antigravity']).toBe('chip:A')
  expect(logos['omp']).toBe('chip:O')
  expect(logos['mistral-vibe']).toBe('chip:M')

  await app.page.getByTestId('provider-list-row-claude-native').click()
  await expect(app.page.getByTestId('provider-detail')).toBeVisible()

  // One status line: the banner's sentence is the only place the status (and the account count) reads.
  const banner = app.page.getByTestId('provider-status-banner-claude-native')
  await expect(banner).toContainText(/is ready/)
  await expect(banner).toContainText(/2 accounts/)
  const statusCount = await app.page.evaluate(() => {
    const detail = document.querySelector('[data-testid="provider-detail"]')
    if (!detail) return -1
    let n = 0
    for (const el of detail.querySelectorAll('*')) {
      // Only the element's own text nodes: a wrapping ancestor never counts as a second line.
      const own = Array.from(el.childNodes)
        .filter((c) => c.nodeType === Node.TEXT_NODE)
        .map((c) => c.textContent ?? '')
        .join('')
      if (/is ready|all healthy|need attention/.test(own)) n++
    }
    return n
  })
  expect(statusCount).toBe(1)

  // The select matches the account rows' type size (14px at every width, no md:-scaled 16px).
  const sizes = await app.page.evaluate(() => {
    const pick = (sel: string) => {
      const el = document.querySelector(sel)
      return el ? getComputedStyle(el).fontSize : null
    }
    return {
      select: pick('[data-testid="provider-default-model-picker-claude-native"]'),
      accountName: pick('[data-testid="accounts-list"] li .text-ui-base'),
    }
  })
  expect(sizes.accountName).toBeTruthy()
  expect(sizes.select).toBe(sizes.accountName)
  expect(sizes.select).toBe('14px')
  await shot(app.page, '18-detail-polish', testInfo)
})

test('PU-07 empty state shows one card per provider', async ({ app }, testInfo) => {
  await stub(app.page, { ...MIXED, accounts: 'none' })
  await openProviders(app)
  await expect(app.page.getByTestId('first-account-card')).toBeVisible()
  await expect(app.page.getByTestId('provider-empty-card-claude-native')).toBeVisible()
  await expect(app.page.getByTestId('provider-empty-state-kimi')).toBeVisible()
  await shot(app.page, '02-empty', testInfo)
})

// Frames only (no assertions beyond reaching the state): one detail per state the rework introduced.
test('PU-frames detail states', async ({ app }, testInfo) => {
  test.skip(!OUT, 'PROV_FRAMES_DIR not set')
  await stub(app.page, MIXED)
  await openProviders(app)
  const states: [string, string][] = [
    ['opencode', '07-detail-not-installed'],
    ['glm', '08-detail-error'],
    ['goose', '09-detail-cooling-down'],
    ['claude-work', '10-detail-instance'],
    ['acme-recipe', '11-detail-recipe'],
  ]
  for (const [id, name] of states) {
    const row = app.page.getByTestId(`provider-list-row-${id}`)
    if (!(await row.isVisible().catch(() => false))) continue
    await row.click()
    await expect(app.page.getByTestId('provider-detail')).toBeVisible()
    await shot(app.page, name, testInfo)
    // One back control (issue 1088): narrow pops the detail through the Settings header's back.
    const back = app.page.getByTestId('provider-detail-back')
    await (await back.isVisible().catch(() => false) ? back : app.page.getByTestId('settings-detail-back')).click()
    await expect(app.page.getByTestId('provider-list')).toBeVisible()
  }
})

test('PU-08 remove-account dialog names the account and the fallback', async ({ app }, testInfo) => {
  await stub(app.page, { ...MIXED, accounts: 'single' })
  await openProviders(app)
  await app.page.getByTestId('provider-list-row-claude-native').click()
  await app.page.getByTestId('provider-row-menu-1').click()
  await app.page.getByTestId('provider-row-remove-1').click()
  const dialog = app.page.getByRole('dialog').filter({ hasText: 'Remove account' })
  await expect(dialog).toContainText('work@example.com')
  await expect(dialog).toContainText('the next run uses the CLI login')
  await shot(app.page, '16-remove-account', testInfo)
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(app.page.getByTestId('settings-section-providers')).toBeVisible()
})

// The Add provider menu must stay anchored to its button, inside the viewport, in a window that is NOT resized while it
// is open: the minimum desktop size and a common one, with the Settings content at the top and scrolled.
for (const [w, h] of [[1280, 800], [800, 520]] as const) {
  test(`PU-09 add menu stays anchored at ${w}x${h}`, async ({ app }, testInfo) => {
    test.skip(testInfo.project.name.endsWith('390'), 'desktop sizes only')
    await stub(app.page, MIXED)
    await app.page.setViewportSize({ width: w, height: h })
    await openProviders(app)
    await expect(app.page.getByText('Checking…')).toHaveCount(0)
    const menuBtn = app.page.getByTestId('providers-add-menu')
    const scroller = app.page.locator('[data-testid="settings-section-providers"]').locator('xpath=ancestor::*[contains(@class,"overflow-y-auto") or contains(@class,"overflow-auto")][1]')
    const checkAnchored = async (label: string) => {
      const items = app.page.getByTestId('providers-add-account')
      await expect(items).toBeVisible()
      const b = (await menuBtn.boundingBox())!
      const m = (await app.page.locator('[data-slot="dropdown-menu-content"]').boundingBox())!
      expect(m.x, `${label}: menu left in viewport`).toBeGreaterThanOrEqual(0)
      expect(m.y, `${label}: menu top in viewport`).toBeGreaterThanOrEqual(0)
      expect(m.x + m.width, `${label}: menu right in viewport`).toBeLessThanOrEqual(w)
      expect(m.y + m.height, `${label}: menu bottom in viewport`).toBeLessThanOrEqual(h)
      const gap = m.y >= b.y + b.height ? m.y - (b.y + b.height) : b.y - (m.y + m.height)
      expect(gap, `${label}: menu within 16px of its button`).toBeLessThanOrEqual(16)
      if (OUT) {
        // Settled: the menu's open animation finished before the capture.
        await app.page.evaluate(async () => {
          await Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => undefined)))
          await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
        })
        fs.mkdirSync(OUT, { recursive: true })
        await app.page.screenshot({ path: path.join(OUT, `17-menu-${label}-${w}x${h}-${testInfo.project.name.split('-')[0]}.png`) })
      }
    }
    // 1. Scroll at the top.
    await scroller.evaluate((e) => { e.scrollTop = 0 })
    await menuBtn.click()
    await checkAnchored('top')
    // 2. Opened, then the dialog scrolls under it: the menu follows its button (or closes), never detaches.
    await scroller.evaluate((e) => { e.scrollTop = 120 })
    await app.page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
    if (await app.page.getByTestId('providers-add-account').isVisible()) await checkAnchored('scrolled-while-open')
    await app.page.keyboard.press('Escape')
    // 3. Scrolled first, then opened (the button stays reachable: scroll only as far as it remains visible).
    await scroller.evaluate((e) => { e.scrollTop = 40 })
    if (await menuBtn.isVisible()) {
      await menuBtn.click()
      await checkAnchored('scrolled-then-open')
    }
  })
}

test('PU-10 Escape from the Providers screen still leaves Settings', async ({ app }) => {
  await stub(app.page, MIXED)
  await openProviders(app)
  await app.page.getByTestId('provider-list-row-claude-native').click()
  await expect(app.page.getByTestId('provider-detail')).toBeVisible()
  // Focus sits inside the detail; a real Escape must be handled by Settings, not swallowed by its own <dialog>.
  await app.page.keyboard.press('Escape')
  await expect(app.page.getByTestId('settings-section-providers')).toHaveCount(0)
})
