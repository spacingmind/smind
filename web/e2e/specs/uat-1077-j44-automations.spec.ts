import fs from 'node:fs'
import path from 'node:path'
import { expect, test } from '../fixtures/test'
import { openRpc } from '../fixtures/rpc'

// J44 (full Automations page) + S-02 (off-state copy): the isolated daemon
// starts with automations off, so the off card is the first state. S-02's fix
// means that card never tells a person to run `smind stop && smind serve` or
// `smind service restart` by hand; the switch row owns it. Turning it on brings
// the full list: a created automation, its history, and a manual fire.
// S-01 rides on the fired task: its sidebar row carries the automation chip.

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

async function shot(page: import('@playwright/test').Page, project: string, name: string) {
  if (!FRAMES) return
  fs.mkdirSync(FRAMES, { recursive: true })
  await settled(page)
  await page.screenshot({ path: path.join(FRAMES, `${name}-${project}.png`), fullPage: false })
}

test('J44/S-01/S-02: the automations page, its off state, a created automation, history and a fired task chip', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const rpc = await openRpc(daemon.url)
  try {
    // A profile the automation can start runs with; the fake provider is "uat".
    await rpc.call('profile.create', { name: 'uat-automation', provider: 'uat', model: 'uat-model' })
  } finally {
    rpc.close()
  }

  await app.openApp()
  // The page opens through the same event the sidebar quick action dispatches.
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('smind:open-automations')))
  await expect(page.getByTestId('automations-screen')).toBeVisible()

  // S-02: the off state explains the feature and holds the switch; it never
  // prints a manual stop/serve or service-restart command.
  const off = page.getByTestId('automations-off-card')
  await expect(off).toBeVisible()
  await expect(off).toContainText('Automations are off')
  await expect(off).not.toContainText('smind stop && smind serve')
  await expect(off).not.toContainText('smind service restart')
  await expect(page.getByTestId('config-automations-enabled-switch')).toBeVisible()
  await shot(page, testInfo.project.name, 'j44-off')

  // Turn it on through the switch (the risky direction asks first).
  await page.getByTestId('config-automations-enabled-switch').click()
  await expect(page.getByTestId('config-automations-enabled-dialog')).toBeVisible()
  await page.getByTestId('config-automations-enabled-dialog-confirm').click()
  await expect(off).toHaveCount(0)
  await expect(page.getByTestId('automation-new-button')).toBeEnabled()

  // Create an automation through the form.
  await page.getByTestId('automation-new-button').click()
  await expect(page.getByTestId('automation-form-dialog')).toBeVisible()
  await page.getByTestId('automation-name').fill('Nightly deps sweep')
  await page.getByTestId('automation-workspace').click()
  await page.getByRole('option', { name: 'alpha', exact: true }).click()
  await expect(page.getByTestId('automation-workspace')).toContainText('alpha')
  await settled(page)
  await page.getByTestId('automation-profile').click()
  const profileOption = page.getByRole('option', { name: 'uat-automation', exact: true })
  await expect(profileOption).toBeVisible()
  await profileOption.click()
  await expect(page.getByTestId('automation-profile')).toContainText('uat-automation')
  await page.getByTestId('automation-model').fill('uat-model')
  await page.getByTestId('automation-cron').fill('*/30 * * * *')
  await page.getByTestId('automation-title').fill('Nightly deps sweep')
  await page.getByTestId('automation-prompt').fill('Check the dependency tree and report.')
  await expect(page.getByTestId('automation-form-submit')).toBeEnabled()
  await page.getByTestId('automation-form-submit').click()
  await expect(page.getByTestId('automation-form-dialog')).toHaveCount(0)

  const created = page.locator('[data-testid^="automation-row-"]').first()
  await expect(created).toBeVisible()
  await expect(created).toContainText('Nightly deps sweep')
  const rowId = (await created.getAttribute('data-testid'))!.replace('automation-row-', '')
  await shot(page, testInfo.project.name, 'j44-list')

  // History opens on the real audit store: empty before any signal.
  await page.getByTestId(`automation-history-${rowId}`).click()
  await expect(page.getByTestId('automation-history-dialog')).toBeVisible()
  await expect(page.getByTestId('automation-audit-empty')).toContainText('No runs yet')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('automation-history-dialog')).toHaveCount(0)

  // Fire now: the engine starts a task from this automation.
  await page.getByTestId(`automation-fire-${rowId}`).click()
  await expect(page.getByTestId(`automation-fire-result-${rowId}`)).toBeVisible()

  // The same history now lists the manual fire row.
  await page.getByTestId(`automation-history-${rowId}`).click()
  await expect(page.getByTestId('automation-audit-list')).toBeVisible()
  await expect(page.getByTestId('automation-history-dialog')).toContainText('manual')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('automation-history-dialog')).toHaveCount(0)

  // S-01: the fired task's sidebar row carries the automation chip. Query the
  // automation's audit rows for the task id, then open the app and look for it.
  let taskId: number | null = null
  await expect
    .poll(
      async () => {
        const rpc = await openRpc(daemon.url)
        try {
          const res = await rpc.call<{ rows?: Array<{ taskId?: number | null }> }>('automation.audit', { id: Number(rowId) })
          taskId = res.rows?.find((r) => r.taskId != null)?.taskId ?? null
          return taskId ?? 0
        } finally {
          rpc.close()
        }
      },
      { timeout: 20_000 },
    )
    .toBeGreaterThan(0)
  if (taskId === null) throw new Error('the fired automation created no task')

  // A fresh tree read (the task.created event carries no automation link, so
  // the live row is plain until the next refetch). Then the chip is present.
  await app.openApp()
  await app.openDrawer()
  const item = page.locator(`[data-testid=sidebar-task-item][data-task-id="${taskId}"]`)
  await expect(item).toBeVisible()
  await expect(item.getByTestId('task-title')).toContainText('Nightly deps sweep')
  const chip = item.getByTestId('automation-chip')
  await expect(chip).toHaveCount(1)
  // S-01: below 18rem of sidebar the label is hidden, so the task title keeps the line (the glyph stays).
  const label = chip.locator('span')
  await expect(label).toBeHidden()
  await shot(page, testInfo.project.name, 's01-chip')
})
