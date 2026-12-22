import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { openTaskByLink } from '../fixtures/open-task'
import { type App, expect, test } from '../fixtures/test'

// Covers #1069: question card (single, multi, text, error) and permission card (pending,
// reason expanded, failed answer / error) across light/dark × 390/1280 viewports.
// Frames are written only when PERM_QUESTION_FRAMES_DIR is set (never committed to git).

type Question = {
  id: string
  header?: string
  text: string
  kind: 'single' | 'multi' | 'text'
  options?: { id: string; label: string; description?: string }[]
  allowOther?: boolean
}

type WsBridge = {
  ask(requestId: string, questions: Question[]): void
  failNextAnswerQuestion(message: string): void
  failNextRespondPermission(message: string): void
  attached(): Promise<void>
}

async function createWsBridge(page: Page, runId: string): Promise<WsBridge> {
  let attachId = ''
  let toPage: ((data: string) => void) | undefined
  let nextQuestionError: string | null = null
  let nextPermissionError: string | null = null
  let onAttached: () => void = () => {}
  const attachedP = new Promise<void>((resolve) => (onAttached = resolve))

  await page.routeWebSocket(/\/ws/, (ws) => {
    const server = ws.connectToServer()
    toPage = (data) => ws.send(data)
    server.onMessage((m) => ws.send(m))
    ws.onMessage((m) => {
      let msg: { id?: string; method?: string; params?: Record<string, unknown> } = {}
      try {
        msg = JSON.parse(String(m))
      } catch {
        /* non-json frame */
      }
      if (msg.method === 'run.attach' && msg.params?.runId === runId) {
        attachId = String(msg.id)
        onAttached()
      }
      if (msg.method === 'run.answerQuestion') {
        if (nextQuestionError !== null) {
          const message = nextQuestionError
          nextQuestionError = null
          ws.send(JSON.stringify({ id: msg.id, error: { code: -32000, message } }))
          return
        }
        ws.send(JSON.stringify({ id: msg.id, result: {} }))
        return
      }
      if (msg.method === 'run.respondPermission' && nextPermissionError !== null) {
        const message = nextPermissionError
        nextPermissionError = null
        ws.send(JSON.stringify({ id: msg.id, error: { code: -32000, message } }))
        return
      }
      server.send(m)
    })
  })

  return {
    ask: (requestId, questions) =>
      toPage?.(JSON.stringify({ id: attachId, event: 'question_request', params: { requestId, request: { source: 'ask_user', questions } } })),
    failNextAnswerQuestion: (message) => {
      nextQuestionError = message
    },
    failNextRespondPermission: (message) => {
      nextPermissionError = message
    },
    attached: () => attachedP,
  }
}

async function assertNoHorizontalOverflow(page: Page, cardTestId: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)
  expect(overflow).toBe(false)
  const card = page.getByTestId(cardTestId)
  const box = await card.boundingBox()
  expect(box).not.toBeNull()
  expect(box!.width).toBeLessThanOrEqual(page.viewportSize()!.width)
}

async function captureFrame(page: Page, testInfo: TestInfo, name: string) {
  const dir = process.env.PERM_QUESTION_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`), animations: 'disabled' })
}

async function openHangTaskWithBridge(app: App, testInfo: TestInfo, tag: string) {
  const title = `${tag}-${testInfo.project.name}-${testInfo.repeatEachIndex}`
  const t = await app.createTask(title, { scenario: 'hang', prompt: 'Wait for structured question' })
  const bridge = await createWsBridge(app.page, t.runId as string)
  await openTaskByLink(app, t, title)
  await bridge.attached()
  return bridge
}

test('PQ-01 question card renders single, multi, text, and error states cleanly across viewports and themes', async ({ app }, testInfo) => {
  const { page } = app

  // 1. single-choice state
  const singleBridge = await openHangTaskWithBridge(app, testInfo, 'pq-q-single')
  singleBridge.ask('rq-single', [
    {
      id: 'db',
      header: 'Database',
      text: 'Which database should the new service use?',
      kind: 'single',
      options: [
        { id: 'pg', label: 'PostgreSQL', description: 'Managed, strong consistency, matches other services.' },
        { id: 'sqlite', label: 'SQLite', description: 'Embedded, no extra infrastructure, single writer.' },
        { id: 'mongo', label: 'MongoDB', description: 'Document store with flexible schema.' },
      ],
    },
  ])
  await expect(page.getByTestId('question-card')).toBeVisible()
  await expect(page.getByTestId('question-waiting-badge')).toHaveText('Waiting for your response')
  await expect(page.getByTestId('question-submit')).toBeDisabled()
  await page.getByTestId('question-option-db-sqlite').check()
  await expect(page.getByTestId('question-submit')).toBeEnabled()
  await assertNoHorizontalOverflow(page, 'question-card')
  await captureFrame(page, testInfo, 'question-single')

  // 2. error state on failed question submit (draft preserved, card stays interactive)
  singleBridge.failNextAnswerQuestion('run.answerQuestion: runs: question request "rq-single": question "db": unknown option "sqlite"')
  await page.getByTestId('question-submit').click()
  const qError = page.getByTestId('question-error')
  await expect(qError).toBeVisible()
  await expect(qError).toContainText('That choice is no longer offered. Pick again.')
  const details = page.getByTestId('question-error-details')
  await details.locator('summary').click()
  await expect(details).toContainText('unknown option "sqlite"')
  await expect(page.getByTestId('question-option-db-sqlite')).toBeChecked()
  await expect(page.getByTestId('question-submit')).toBeEnabled()
  await assertNoHorizontalOverflow(page, 'question-card')
  await captureFrame(page, testInfo, 'question-error')
})

test('PQ-02 question card renders multi-select (with Other) cleanly', async ({ app }, testInfo) => {
  const { page } = app

  const multiBridge = await openHangTaskWithBridge(app, testInfo, 'pq-q-multi')
  multiBridge.ask('rq-multi', [
    {
      id: 'env',
      header: 'Targets',
      text: 'Which environments should the deploy cover?',
      kind: 'multi',
      allowOther: true,
      options: [
        { id: 'dev', label: 'Development', description: 'Shared dev cluster.' },
        { id: 'stg', label: 'Staging', description: 'Pre-production verification.' },
        { id: 'prod', label: 'Production', description: 'Requires release manager approval.' },
      ],
    },
  ])
  await expect(page.getByTestId('question-card')).toBeVisible()
  await page.getByTestId('question-option-env-dev').check()
  await page.getByTestId('question-option-env-stg').check()
  await page.getByTestId('question-other-env').fill('canary in eu-west')
  await expect(page.getByTestId('question-submit')).toBeEnabled()
  await assertNoHorizontalOverflow(page, 'question-card')
  await captureFrame(page, testInfo, 'question-multi')
})

test('PQ-03 question card renders free-text state cleanly', async ({ app }, testInfo) => {
  const { page } = app

  const textBridge = await openHangTaskWithBridge(app, testInfo, 'pq-q-text')
  textBridge.ask('rq-text', [
    {
      id: 'pkg',
      header: 'Package name',
      text: 'What should the new package be called?',
      kind: 'text',
    },
  ])
  await expect(page.getByTestId('question-card')).toBeVisible()
  await expect(page.getByTestId('question-submit')).toBeDisabled()
  await page.getByTestId('question-text-pkg').fill('billing-core')
  await expect(page.getByTestId('question-submit')).toBeEnabled()
  await assertNoHorizontalOverflow(page, 'question-card')
  await captureFrame(page, testInfo, 'question-text')
})

test('PQ-04 permission card renders pending, reason expanded, and failed-answer error states cleanly', async ({ app }, testInfo) => {
  const { page } = app
  const title = `pq-perm-${testInfo.project.name}-${testInfo.repeatEachIndex}`
  const t = await app.createTask(title, { scenario: 'permission', prompt: 'Update src/app.go to use the new value' })
  const bridge = await createWsBridge(page, t.runId as string)
  await openTaskByLink(app, t, title)
  await bridge.attached()

  // 1. pending state (reason collapsed)
  const card = page.getByTestId('permission-card')
  await expect(card).toBeVisible()
  await expect(page.getByTestId('permission-waiting-badge')).toHaveText('Waiting for your response')
  const reasonToggle = page.getByTestId('permission-deny-with-reason')
  await expect(reasonToggle).toBeVisible()
  await expect(reasonToggle).toHaveAttribute('aria-expanded', 'false')
  await expect(page.getByTestId('permission-deny-reason')).toHaveCount(0)
  await assertNoHorizontalOverflow(page, 'permission-card')
  await captureFrame(page, testInfo, 'permission-pending')

  // 2. reason expanded state (text survives collapse + reopen)
  const reasonText = 'Run the unit tests only and leave the config file untouched.'
  await reasonToggle.click()
  await expect(reasonToggle).toHaveAttribute('aria-expanded', 'true')
  const reasonInput = page.getByTestId('permission-deny-reason')
  await expect(reasonInput).toBeVisible()
  await reasonInput.fill(reasonText)
  await assertNoHorizontalOverflow(page, 'permission-card')
  await captureFrame(page, testInfo, 'permission-reason-expanded')

  await reasonToggle.click()
  await expect(page.getByTestId('permission-deny-reason')).toHaveCount(0)
  await reasonToggle.click()
  await expect(page.getByTestId('permission-deny-reason')).toHaveValue(reasonText)

  // 3. failed permission answer (error state; buttons re-enabled and card stays mounted)
  bridge.failNextRespondPermission('run.respondPermission: relay connection closed')
  await page.getByTestId('chat-permission-option-2').click()
  const errBox = page.getByTestId('permission-respond-error')
  await expect(errBox).toBeVisible()
  await expect(errBox).toContainText('Could not send your answer. Try again.')
  await expect(errBox).toContainText('relay connection closed')
  await expect(page.getByTestId('chat-permission-option-0')).toBeEnabled()
  await expect(page.getByTestId('chat-permission-option-2')).toBeEnabled()
  await assertNoHorizontalOverflow(page, 'permission-card')
  await captureFrame(page, testInfo, 'permission-error')
})
