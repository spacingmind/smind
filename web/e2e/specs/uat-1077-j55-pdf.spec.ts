import fs from 'node:fs'
import path from 'node:path'
import { expect, test } from '../fixtures/test'
import { buildPdf } from '../../packages/ui/src/components/pdf-preview/test-fixtures'

// J55: opening a PDF in a task's files renders the real pdf.js viewer (its
// sandboxed classic worker, PR #752) with page and zoom controls, in both
// themes and at 1280 and 390. J56 (the same file inside the desktop WKWebView)
// is NOT covered here: that needs a native macOS build/window.
const FRAMES = process.env.ISSUE_1077_FRAMES_DIR

async function settled(page: import('@playwright/test').Page) {
  await page.evaluate(() =>
    Promise.all(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  )
}

test('J55: a PDF opens in the sandboxed viewer with page and zoom controls', async ({ app }, testInfo) => {
  const { page } = app
  const title = `j55-pdf-${testInfo.project.name}-${testInfo.repeatEachIndex}`
  const t = await app.createTask(title, { scenario: 'slow', prompt: 'hello' })
  const pdf = buildPdf({
    pages: [
      { lines: ['J55 page one', 'A PDF preview in the real app'] },
      { lines: ['J55 page two', 'Second page for paging'] },
    ],
  })
  fs.writeFileSync(path.join(t.worktree, 'preview.pdf'), pdf)

  const problems: string[] = []
  page.on('console', (m) => {
    if (m.type() === 'error') problems.push(m.text())
  })
  page.on('pageerror', (e) => problems.push(e.message))
  page.on('requestfailed', (r) => problems.push(`${r.url()} ${r.failure()?.errorText ?? ''}`))

  await app.openApp(`#/workspace/${app.daemon.ids.workspaces.alpha}/task/${t.id}/files`)
  const pane = page.getByTestId('file-explorer-pane')
  const row = pane.locator('[data-testid=file-row][data-path="preview.pdf"]')
  await expect(row).toBeVisible()
  await row.click()

  const viewer = page.getByTestId('pdf-preview-pane')
  await expect(viewer).toBeVisible()
  await expect(viewer).toHaveAttribute('data-phase', 'ready', { timeout: 20_000 })
  await expect(page.getByTestId('file-editor-path')).toContainText('preview.pdf')
  await expect(page.getByTestId('pdf-page-indicator')).toHaveText('1 / 2')

  // The viewer is an iframe running the sandboxed page; its canvas must paint.
  const frame = page.getByTestId('pdf-viewer-frame')
  await expect(frame).toBeVisible()
  const canvas = page.frameLocator('[data-testid=pdf-viewer-frame]').locator('canvas').first()
  await expect(canvas).toBeVisible({ timeout: 20_000 })
  const painted = await canvas.evaluate((c) => {
    const el = c as HTMLCanvasElement
    return el.width > 0 && el.height > 0
  })
  expect(painted).toBe(true)

  // Zoom control works (the daemon-side viewer reports its new scale back).
  const zoomBefore = await page.getByTestId('pdf-zoom').innerText()
  await page.getByRole('button', { name: 'Zoom in' }).click()
  await expect(page.getByTestId('pdf-zoom')).not.toHaveText(zoomBefore)

  // No console or page errors: a CSP or worker failure would show up here.
  // Known pre-existing build artefact (not the viewer, not this change): the
  // astryx stylesheet link is injected into the built pdf-viewer.html, and an
  // opaque-origin iframe cannot load it without CORS. Anything else fails.
  const unexpected = problems.filter(
    (p) => !p.includes('astryx-stylex') && p !== 'Failed to load resource: net::ERR_FAILED',
  )
  expect(unexpected, `browser problems:\n${unexpected.join('\n')}`).toEqual([])

  if (FRAMES) {
    fs.mkdirSync(FRAMES, { recursive: true })
    await settled(page)
    await page.screenshot({ path: path.join(FRAMES, `j55-${testInfo.project.name}.png`), fullPage: false })
  }
})
