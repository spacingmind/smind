import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { twoPagePdf } from '../fixtures/pdf'
import { openRpc } from '../fixtures/rpc'
import { expect, test } from '../fixtures/test'

async function settleForFrame(page: Page) {
  // Narrow: the drawer sheet is closing under the page; frame the settled page.
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await expect(page.getByTestId('sidebar-quick-actions')).toHaveCount(0)
  }
  await page.evaluate(async () => {
    await document.fonts?.ready
    const anims = (document.getAnimations?.() ?? []).filter((a) => {
      const t = a.effect?.getComputedTiming?.()
      return !t || t.iterations !== Infinity
    })
    await Promise.allSettled(anims.map((a) => a.finished.catch(() => undefined)))
  })
}

async function frame(page: Page, testInfo: TestInfo, name: string) {
  const dir = process.env.JOURNEY_FRAMES_DIR
  if (!dir) return
  await settleForFrame(page)
  fs.mkdirSync(dir, { recursive: true })
  await page.screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`) })
}

test('J44_automations list, new-automation form and seeded-rule history render without firing', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const suffix = `${testInfo.project.name}-${testInfo.repeatEachIndex}-${Date.now()}`
  const ruleName = `J44 seeded rule ${suffix}`
  const profileName = `j44-uat-${suffix}`
  const configFile = path.join(daemon.home, 'config.yaml')
  const prevConfigFile = fs.readFileSync(configFile, 'utf8')
  const rpc = await openRpc(daemon.url)
  const prev = await rpc.call('config.get', { keys: ['automations.enabled', 'automations.paused'] })
  const prevMap = Object.fromEntries((prev.keys as { key: string; value: string }[]).map((k) => [k.key, k.value === 'true']))
  let automationId: number | undefined
  let profileId: number | undefined
  try {
    await rpc.call('config.set', { key: 'automations.enabled', value: true })
    await rpc.call('config.set', { key: 'automations.paused', value: true })

    const profile = await rpc.call('profile.create', { name: profileName, provider: 'uat' })
    profileId = profile.ID ?? profile.id
    const created = await rpc.call('automation.create', {
      name: ruleName,
      workspaceId: daemon.ids.workspaces.alpha,
      enabled: false,
      signal: { kind: 'cron', cron: '0 9 * * 1-5' },
      template: {
        profileId,
        model: 'uat-model',
        mode: 'default',
        titleTemplate: 'J44 seeded {{signal.scheduledAt}}',
        promptTemplate: 'Seeded automation for J44 history.',
        budgetUsd: 1,
        maxRunMinutes: 5,
      },
      rails: { maxRunsPerHour: 1, pauseAfterFailures: 1, memoryEnabled: false },
    })
    automationId = created.id ?? created.ID

    await app.openApp()
    await app.openDrawer()
    await page.getByTestId('sidebar-quick-automations').click()
    await expect(page.getByTestId('automations-screen')).toBeVisible()
    await expect(page.getByTestId('automations-list')).toBeVisible()
    const row = page.getByTestId('automations-list').locator('li').filter({ hasText: ruleName }).first()
    await expect(row).toBeVisible()
    await expect(row).toHaveAttribute('data-state', 'disabled')
    await expect(page.getByTestId('automations-paused')).toBeVisible()
    await frame(page, testInfo, 'j44-automations-list')

    await page.getByTestId('automation-new-button').click()
    const dialog = page.getByTestId('automation-form-dialog')
    await expect(dialog).toBeVisible()
    await dialog.getByTestId('automation-name').fill('J44 draft')
    await dialog.getByTestId('automation-cron').fill('0 9 * * 1-5')
    await expect(dialog.getByTestId('automation-cron-preview')).toBeVisible()
    await dialog.getByTestId('automation-kind-github.workflow_run').click()
    await expect(dialog.getByTestId('automation-workflow')).toBeVisible()
    await dialog.getByTestId('automation-kind-cron').click()
    await expect(dialog.getByTestId('automation-cron')).toBeVisible()
    await frame(page, testInfo, 'j44-automations-form')
    await dialog.getByTestId('automation-form-cancel').click()
    await expect(dialog).toHaveCount(0)

    await row.getByRole('button', { name: 'History' }).click()
    const history = page.getByTestId('automation-history-dialog')
    await expect(history).toBeVisible()
    await expect(history).toContainText(`History: ${ruleName}`)
    await expect(history.getByTestId('automation-audit-empty')).toBeVisible()
    await frame(page, testInfo, 'j44-automations-history')
    await page.keyboard.press('Escape')
    await expect(history).toHaveCount(0)
  } finally {
    try {
      if (automationId !== undefined) await rpc.call('automation.delete', { id: automationId })
    } catch {
      /* cleanup best-effort */
    }
    try {
      if (profileId !== undefined) await rpc.call('profile.delete', { id: profileId })
    } catch {
      /* cleanup best-effort; profile may be referenced or undeletable in this fixture */
    }
    try {
      await rpc.call('config.set', { key: 'automations.enabled', value: prevMap['automations.enabled'] ?? false })
      await rpc.call('config.set', { key: 'automations.paused', value: prevMap['automations.paused'] ?? false })
    } finally {
      // Restore the exact pre-test config.yaml so specs running later on the same worker (e.g. UC5-01)
      // do not inherit a serialized `automations:` block written by config.set.
      fs.writeFileSync(configFile, prevConfigFile)
      rpc.close()
    }
  }
})

test('J55_pdf_preview renders a real two-page PDF with zoom and paging controls', async ({ app }, testInfo) => {
  const { page } = app
  await page.addInitScript(() => {
    window.addEventListener('securitypolicyviolation', (e) => {
      console.error(`CSP:${e.violatedDirective}:${e.blockedURI}`)
    })
  })
  const problems: string[] = []
  const note = (kind: string, msg: string) => problems.push(`${kind}: ${msg}`)
  page.on('console', (m) => {
    if (m.type() === 'error') note('console.error', m.text())
  })
  page.on('pageerror', (e) => note('pageerror', e.stack || e.message))
  page.on('requestfailed', (r) => {
    const err = r.failure()?.errorText ?? ''
    if (!/ERR_ABORTED/.test(err)) note('requestfailed', `${r.method()} ${r.url()} ${err}`)
  })

  const title = `j55-${testInfo.project.name}-${testInfo.repeatEachIndex}`
  const t = await app.createTask(title)
  fs.writeFileSync(path.join(t.worktree, 'sample.pdf'), twoPagePdf())

  await app.openApp(`#/workspace/${app.daemon.ids.workspaces.alpha}/task/${t.id}/files`)
  const pane = page.getByTestId('file-explorer-pane')
  await expect(pane.getByTestId('file-row').filter({ hasText: 'sample.pdf' }).first()).toBeVisible()
  await pane.getByTestId('file-row').filter({ hasText: 'sample.pdf' }).first().click()

  const preview = page.getByTestId('pdf-preview-pane')
  await expect(preview).toHaveAttribute('data-phase', 'ready', { timeout: 20_000 })
  await expect(page.getByTestId('pdf-page-indicator')).toHaveText('1 / 2')
  const frameHandle = page.getByTestId('pdf-viewer-frame')
  await expect(frameHandle).toBeVisible()
  await expect(frameHandle).toHaveAttribute('sandbox', /allow-scripts/)
  const sandbox = await frameHandle.getAttribute('sandbox')
  expect(sandbox ?? '').not.toContain('allow-same-origin')
  const pdfViewer = page.frameLocator('[data-testid="pdf-viewer-frame"]')
  await expect(pdfViewer.locator('canvas').first()).toBeVisible()
  const pageOneText = pdfViewer.locator('.textLayer').filter({ hasText: 'Page one of two' }).first()
  await expect(pageOneText).toBeVisible()
  await expect(pageOneText).toContainText('Page one of two')

  const zoomBefore = await page.getByTestId('pdf-zoom').innerText()
  const widthBefore = await pdfViewer.locator('canvas').first().evaluate((el) => (el as HTMLCanvasElement).style.width)
  await page.getByRole('button', { name: 'Zoom in' }).click()
  await expect(page.getByTestId('pdf-zoom')).not.toHaveText(zoomBefore)
  await expect
    .poll(async () => pdfViewer.locator('canvas').first().evaluate((el) => (el as HTMLCanvasElement).style.width))
    .not.toBe(widthBefore)
  const zoomed = await page.getByTestId('pdf-zoom').innerText()
  const zoomedPx = await pdfViewer.locator('canvas').first().evaluate((el) => (el as HTMLCanvasElement).style.width)
  await page.getByRole('button', { name: 'Zoom out' }).click()
  await expect(page.getByTestId('pdf-zoom')).not.toHaveText(zoomed)
  await expect
    .poll(async () => pdfViewer.locator('canvas').first().evaluate((el) => (el as HTMLCanvasElement).style.width))
    .not.toBe(zoomedPx)

  await preview.focus()
  await page.keyboard.press('PageDown')
  await expect(page.getByTestId('pdf-page-indicator')).toHaveText('2 / 2')
  const pageTwoText = pdfViewer.locator('.textLayer').filter({ hasText: 'Page two of two' }).first()
  await expect(pageTwoText).toBeVisible()
  await expect(pageTwoText).toContainText('Page two of two')
  await page.keyboard.press('PageUp')
  await expect(page.getByTestId('pdf-page-indicator')).toHaveText('1 / 2')
  await expect(pdfViewer.locator('.textLayer').filter({ hasText: 'Page one of two' }).first()).toBeVisible()

  await frameHandle.scrollIntoViewIfNeeded()
  await frame(page, testInfo, 'j55-pdf-preview')

  expect(problems, `unexpected browser/page/CSP errors:\n${problems.join('\n')}`).toEqual([])
})
