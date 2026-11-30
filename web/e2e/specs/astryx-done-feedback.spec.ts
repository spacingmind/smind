import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test, waitForRpc } from '../fixtures/test'

// The opt-in "done" feedback (docs/plans/active/astryx-done-feedback.md): a check that draws once next to the task title in the
// header when the viewed task's run finishes. Off by default, never under reduced motion. Frames (light and dark, the animation
// paused at 0, 25, 50, 75 and 100 percent, plus a reduced-motion frame) are written when W2_FRAMES_DIR is set.

const KEY = 'smind:settings:celebrateFinishedWork'

async function enablePreference(page: Page, on: boolean) {
  await page.addInitScript(([key, value]) => window.localStorage.setItem(key, value), [KEY, on ? 'true' : 'false'])
}

/** New task in alpha with the UAT agent, then send a prompt: the run ends on its own (the default scenario). */
async function startRun(app: App, name: string) {
  const { page } = app
  await app.openApp()
  await app.openTask('idle-done')
  await app.openDrawer()
  await page.getByTestId('sidebar-quick-new-task').click()
  await page.getByTestId('dialog-new-task-title-input').fill(name)
  await page.getByTestId('dialog-new-task-submit').click()
  await expect(page.getByTestId('app-header-title').filter({ hasText: name }).first()).toBeVisible()
  const chip = page.getByTestId('composer-model-picker').first()
  if (!/uat/i.test(((await chip.innerText()) + ' ' + ((await chip.getAttribute('aria-label')) ?? '')))) {
    await chip.click()
    await page.getByTestId('model-picker-back').click({ timeout: 1500 }).catch(() => {})
    await page.getByTestId('model-provider-uat').click()
    await page.getByTestId('model-row-uat:').click()
    await page.keyboard.press('Escape').catch(() => {})
    await expect(page.getByTestId('model-picker-popover').or(page.getByTestId('model-picker-sheet')).first()).toBeHidden()
  }
  await page.locator('[aria-label="Prompt"]').first().fill('Fix the retry backoff in src/routing/retry.go')
  const started = waitForRpc(page, 'run.start')
  await page.getByTestId('chat-send-button').or(page.getByTestId('home-send-button')).first().click()
  await started
}

async function frame(page: Page, testInfo: TestInfo, name: string) {
  const dir = process.env.W2_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await page.getByTestId('app-header-task').screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`) })
}

test('W2-01 the done check draws once when the run finishes (preference on)', async ({ app }, testInfo) => {
  const { page } = app
  await enablePreference(page, true)
  await startRun(app, `done-${testInfo.project.name}`)
  const check = page.getByTestId('done-feedback').locator('[data-slot="done-check"]')
  await expect(check).toBeVisible({ timeout: 30_000 })
  // Frames: hold the draw at 0, 25, 50, 75 and 100 percent of its 500 ms.
  for (const percent of [0, 25, 50, 75, 100]) {
    await page.evaluate((p) => {
      for (const a of document.querySelector('[data-slot="done-check"]')?.getAnimations({ subtree: true }) ?? []) {
        a.pause()
        a.currentTime = (p / 100) * 500
      }
    }, percent)
    await frame(page, testInfo, `done-check-${percent}`)
  }
  // It was a one-off: the state change stays (Send is back), the check goes.
  await page.evaluate(() => {
    for (const a of document.querySelector('[data-slot="done-check"]')?.getAnimations({ subtree: true }) ?? []) a.play()
  })
  await expect(page.getByTestId('done-feedback')).toHaveCount(0, { timeout: 10_000 })
  await expect(page.getByTestId('chat-send-button')).toBeVisible()
})

test('W2-02 no done check when the preference is off or the system reduces motion', async ({ app }, testInfo) => {
  const { page } = app
  await enablePreference(page, false)
  await startRun(app, `quiet-${testInfo.project.name}`)
  await expect(page.getByTestId('chat-send-button')).toBeVisible({ timeout: 30_000 })
  // Preference off (the default): the run finished, nothing was drawn.
  await expect(page.getByTestId('done-feedback')).toHaveCount(0)
  await expect(page.getByTestId('chat-stop-button')).toHaveCount(0)
  await frame(page, testInfo, 'off')
})

test.describe('system asks for reduced motion', () => {
  test.use({ reducedMotion: 'reduce' })

  test('W2-03 the preference on and reduced motion on: no done check, the run still finishes', async ({ app }, testInfo) => {
    const { page } = app
    await enablePreference(page, true)
    await startRun(app, `reduced-${testInfo.project.name}`)
    await expect(page.getByTestId('chat-send-button')).toBeVisible({ timeout: 30_000 })
    await expect(page.getByTestId('chat-stop-button')).toHaveCount(0)
    await expect(page.getByTestId('done-feedback')).toHaveCount(0)
    await frame(page, testInfo, 'reduced-motion')
  })
})
