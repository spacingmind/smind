import fs from 'node:fs'
import path from 'node:path'
import { type Page, type TestInfo } from '@playwright/test'
import { openRpc } from '../fixtures/rpc'
import { expect, test } from '../fixtures/test'

async function settleForFrame(page: Page) {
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
  const dir = process.env.UAT_FRAMES_DIR
  if (!dir) return
  await settleForFrame(page)
  fs.mkdirSync(dir, { recursive: true })
  await page.screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`) })
}

const SAMPLE_FILES: Array<{
  slug: string
  filename: string
  minDistinctSyntaxColors: number
  content: string
}> = [
  {
    slug: 'go',
    filename: 'sample.go',
    minDistinctSyntaxColors: 3,
    content: [
      'package sample',
      '',
      'import (',
      '\t"fmt"',
      '\t"time"',
      ')',
      '',
      '// Summary describes a highlight check.',
      'type Summary struct {',
      '\tName    string',
      '\tCount   int',
      '\tEnabled bool',
      '}',
      '',
      'func FormatSummary(s Summary) string {',
      '\tif !s.Enabled || s.Count <= 0 {',
      '\t\treturn "disabled"',
      '\t}',
      '\treturn fmt.Sprintf("%s: %d at %s", s.Name, s.Count, time.UTC.String())',
      '}',
      '',
    ].join('\n'),
  },
  {
    slug: 'ts',
    filename: 'sample.ts',
    minDistinctSyntaxColors: 3,
    content: [
      '// TypeScript syntax highlighting verification',
      'export interface TokenReport {',
      '  readonly language: string;',
      '  readonly tokenCount: number;',
      '  readonly passed: boolean;',
      '}',
      '',
      'const PATTERN = /^[a-z0-9-]+$/i;',
      '',
      'export function summarizeReport(report: TokenReport): string {',
      '  if (!report.passed || !PATTERN.test(report.language)) {',
      '    return `failed:${report.language}`;',
      '  }',
      '  return `${report.language} (${report.tokenCount} tokens)`;',
      '}',
      '',
    ].join('\n'),
  },
  {
    slug: 'json',
    filename: 'sample.json',
    minDistinctSyntaxColors: 2,
    content: [
      '{',
      '  "name": "smind-uat",',
      '  "version": 4,',
      '  "enabled": true,',
      '  "deprecated": null,',
      '  "languages": ["go", "typescript", "json", "markdown"]',
      '}',
      '',
    ].join('\n'),
  },
  {
    slug: 'md',
    filename: 'sample.md',
    minDistinctSyntaxColors: 1,
    content: [
      '# Syntax Highlighting Check',
      '',
      'Verifies **bold**, *italic*, and `inline code` in Markdown.',
      '',
      '## Checklist',
      '',
      '- [x] Light and dark palettes via `--syntax-*` tokens',
      '- [x] Reference [smind docs](https://example.com/docs)',
      '',
    ].join('\n'),
  },
]

test('A-04 file editor highlights Go, TypeScript, JSON and Markdown with --syntax-* tokens', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const title = `a04-syntax-${testInfo.project.name}-${testInfo.repeatEachIndex}`
  const t = await app.createTask(title)

  for (const sample of SAMPLE_FILES) {
    fs.writeFileSync(path.join(t.worktree, sample.filename), sample.content)
  }

  await app.openApp(`#/workspace/${daemon.ids.workspaces.alpha}/task/${t.id}/files`)

  for (let i = 0; i < SAMPLE_FILES.length; i++) {
    const sample = SAMPLE_FILES[i]
    if (i > 0) {
      await page.getByTestId('right-panel-back').click()
    }
    const explorer = page.getByTestId('file-explorer-pane')
    await expect(explorer).toBeVisible()

    const row = explorer.getByTestId('file-row').filter({ hasText: sample.filename }).first()
    await expect(row).toBeVisible()
    await row.click()

    await expect(page.getByTestId('file-editor-path')).toContainText(sample.filename)
    const editor = page.getByTestId('file-editor')
    await expect(editor.locator('.cm-content')).toBeVisible()

    // Wait for the lazy @codemirror/lang-* grammar chunk to load and paint --syntax-* token spans.
    await expect
      .poll(
        async () => {
          return editor.evaluate((root) => {
            const content = root.querySelector('.cm-content')
            if (!content) return 0
            const baseColor = getComputedStyle(content).color
            const tokenNames = [
              '--syntax-keyword',
              '--syntax-string',
              '--syntax-comment',
              '--syntax-number',
              '--syntax-function',
              '--syntax-type',
              '--syntax-attr',
              '--syntax-meta',
              '--syntax-regexp',
              '--syntax-symbol',
              '--syntax-builtin',
            ]
            // Resolve each --syntax-* variable through a temporary probe so rgb(...) values match getComputedStyle.
            const probe = document.createElement('span')
            probe.style.display = 'none'
            document.body.appendChild(probe)
            const palette = new Set<string>()
            for (const name of tokenNames) {
              probe.style.color = `var(${name})`
              const resolved = getComputedStyle(probe).color
              if (resolved && resolved !== baseColor) palette.add(resolved)
            }
            probe.remove()

            const matched = new Set<string>()
            for (const span of content.querySelectorAll('span')) {
              if (!span.textContent?.trim()) continue
              const c = getComputedStyle(span).color
              if (palette.has(c)) matched.add(c)
            }
            return matched.size
          })
        },
        { message: `expected >= ${sample.minDistinctSyntaxColors} --syntax-* highlight colors in ${sample.filename}` },
      )
      .toBeGreaterThanOrEqual(sample.minDistinctSyntaxColors)

    const stats = await editor.evaluate((root) => {
      const content = root.querySelector('.cm-content')!
      const baseColor = getComputedStyle(content).color
      const bgColor = getComputedStyle(root.querySelector('.cm-editor')!).backgroundColor
      const tokenNames = [
        '--syntax-keyword',
        '--syntax-string',
        '--syntax-comment',
        '--syntax-number',
        '--syntax-function',
        '--syntax-type',
        '--syntax-attr',
        '--syntax-meta',
        '--syntax-regexp',
        '--syntax-symbol',
        '--syntax-builtin',
      ]
      const probe = document.createElement('span')
      probe.style.display = 'none'
      document.body.appendChild(probe)
      const palette = new Set<string>()
      for (const name of tokenNames) {
        probe.style.color = `var(${name})`
        const resolved = getComputedStyle(probe).color
        if (resolved && resolved !== baseColor) palette.add(resolved)
      }
      probe.remove()

      const matched = new Set<string>()
      for (const span of content.querySelectorAll('span')) {
        if (!span.textContent?.trim()) continue
        const c = getComputedStyle(span).color
        if (palette.has(c)) matched.add(c)
      }
      return {
        distinctColors: matched.size,
        baseColor,
        bgColor,
        docOverflow: document.documentElement.scrollWidth - window.innerWidth,
      }
    })

    expect(stats.distinctColors, `${sample.filename} distinct --syntax-* colors`).toBeGreaterThanOrEqual(
      sample.minDistinctSyntaxColors,
    )
    expect(stats.docOverflow, `${sample.filename} horizontal overflow`).toBeLessThanOrEqual(1)

    await frame(page, testInfo, `a04-${sample.slug}`)
  }
})

test('S-01 automation chip renders cleanly in sidebar and header without squeezing titles', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const suffix = `${testInfo.project.name}-${testInfo.repeatEachIndex}-${Date.now()}`
  const ruleName = `Nightly sweep ${suffix}`
  const profileName = `s01-uat-${suffix}`
  const taskTitle = `Nightly dependency sweep ${suffix}`
  const configFile = path.join(daemon.home, 'config.yaml')
  const prevConfigFile = fs.readFileSync(configFile, 'utf8')
  const rpc = await openRpc(daemon.url)
  const prev = await rpc.call('config.get', { keys: ['automations.enabled', 'automations.paused'] })
  const prevMap = Object.fromEntries((prev.keys as { key: string; value: string }[]).map((k) => [k.key, k.value === 'true']))

  let automationId: number | undefined
  let profileId: number | undefined
  let firedTaskId: number | undefined

  try {
    await rpc.call('config.set', { key: 'automations.enabled', value: true })
    await rpc.call('config.set', { key: 'automations.paused', value: false })

    const profile = await rpc.call('profile.create', { name: profileName, provider: 'uat' })
    profileId = profile.ID ?? profile.id

    const created = await rpc.call('automation.create', {
      name: ruleName,
      workspaceId: daemon.ids.workspaces.alpha,
      enabled: true,
      signal: { kind: 'cron', cron: '0 9 31 2 *' },
      template: {
        profileId,
        model: 'uat-model',
        mode: 'default',
        titleTemplate: taskTitle,
        promptTemplate: 'S-01 automation chip verification.',
        budgetUsd: 1,
        maxRunMinutes: 5,
      },
      // Explicitly disable archiveWhenDone (defaults to true for new non-target automations):
      // otherwise the fast UAT agent finishes with no unmerged changes and CheckArchiveWhenDone
      // auto-archives the task before the sidebar renders it.
      rails: { maxRunsPerHour: 2, pauseAfterFailures: 2, memoryEnabled: false, archiveWhenDone: false },
    })
    automationId = created.id ?? created.ID

    const fired = await rpc.call('automation.fire', { id: automationId })
    firedTaskId = fired.taskId ?? fired.taskID
    expect(firedTaskId, `automation.fire did not start a task: ${JSON.stringify(fired)}`).toBeDefined()

    await app.openApp()
    await app.openDrawer()

    const row = page
      .getByTestId('sidebar-task-row')
      .filter({ has: page.getByTestId('task-title').filter({ hasText: taskTitle }) })
      .first()
    await expect(row).toBeVisible()

    const sidebarChip = row.getByTestId('automation-chip')
    await expect(sidebarChip).toBeVisible()
    await expect(sidebarChip).toHaveAttribute('title', `Started by automation: ${ruleName}`)
    await expect(sidebarChip).toHaveAttribute('aria-label', `Started by automation: ${ruleName}`)
    await expect(sidebarChip.locator('svg')).toBeVisible()

    const sidebarMetrics = await row.evaluate((el) => {
      const titleEl = el.querySelector('[data-testid="task-title"]') as HTMLElement | null
      const chipEl = el.querySelector('[data-testid="automation-chip"]') as HTMLElement | null
      const labelEl = chipEl?.querySelector('span') as HTMLElement | null
      const menu = el.closest('[class*="@container/sb"]') as HTMLElement | null
      return {
        menuWidth: menu?.getBoundingClientRect().width ?? 0,
        titleWidth: titleEl?.getBoundingClientRect().width ?? 0,
        labelDisplay: labelEl ? getComputedStyle(labelEl).display : '',
        docOverflow: document.documentElement.scrollWidth - window.innerWidth,
      }
    })

    // Below 18rem (288px) sidebar width, S-01 hides the "Automation" text and keeps the icon so the title keeps room.
    if (sidebarMetrics.menuWidth > 0 && sidebarMetrics.menuWidth <= 288) {
      expect(sidebarMetrics.labelDisplay).toBe('none')
    }
    expect(sidebarMetrics.titleWidth).toBeGreaterThan(40)
    expect(sidebarMetrics.docOverflow).toBeLessThanOrEqual(1)

    await frame(page, testInfo, 's01-sidebar')

    await row.click()
    const headerTitle = page.getByTestId('app-header-title').filter({ hasText: taskTitle }).first()
    await expect(headerTitle).toBeVisible()
    if (app.narrow) {
      await expect(page.getByTestId('sidebar-quick-actions')).toHaveCount(0)
    }

    const headerChip = page.locator('header').getByTestId('automation-chip').first()
    await expect(headerChip).toBeVisible()
    await expect(headerChip).toHaveAttribute('title', `Started by automation: ${ruleName}`)
    await expect(headerChip).toHaveAttribute('aria-label', `Started by automation: ${ruleName}`)
    const headerChipLabelDisplay = await headerChip.locator('span').evaluate((el) => getComputedStyle(el).display)
    if (app.narrow) {
      expect(headerChipLabelDisplay).toBe('none')
    } else {
      expect(headerChipLabelDisplay).not.toBe('none')
    }

    const headerOverflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(headerOverflow).toBeLessThanOrEqual(1)

    await frame(page, testInfo, 's01-header')
  } finally {
    try {
      if (firedTaskId !== undefined) await rpc.call('task.archive', { id: firedTaskId, force: true })
    } catch {
      /* best-effort cleanup */
    }
    try {
      if (automationId !== undefined) await rpc.call('automation.delete', { id: automationId })
    } catch {
      /* best-effort cleanup */
    }
    try {
      if (profileId !== undefined) await rpc.call('profile.delete', { id: profileId })
    } catch {
      /* best-effort cleanup */
    }
    try {
      await rpc.call('config.set', { key: 'automations.enabled', value: prevMap['automations.enabled'] ?? false })
      await rpc.call('config.set', { key: 'automations.paused', value: prevMap['automations.paused'] ?? false })
    } finally {
      fs.writeFileSync(configFile, prevConfigFile)
      rpc.close()
    }
  }
})

test('S-02 automations off-state card shows live toggle and rails without stale service-restart copy', async ({ app }, testInfo) => {
  const { page, daemon } = app
  const configFile = path.join(daemon.home, 'config.yaml')
  const prevConfigFile = fs.readFileSync(configFile, 'utf8')
  const rpc = await openRpc(daemon.url)
  const prev = await rpc.call('config.get', { keys: ['automations.enabled'] })
  const prevEnabled = ((prev.keys as { key: string; value: string }[])[0]?.value ?? 'false') === 'true'

  try {
    if (prevEnabled) {
      await rpc.call('config.set', { key: 'automations.enabled', value: false })
    }

    await app.openApp()
    await app.openDrawer()
    await page.getByTestId('sidebar-quick-automations').click()
    if (app.narrow) {
      await expect(page.getByTestId('sidebar-quick-actions')).toHaveCount(0)
    }

    const card = page.getByTestId('automations-off-card')
    await expect(card).toBeVisible()
    await expect(card).toContainText('Automations are off')
    await expect(card).toContainText('Rails')
    await expect(card).toContainText('Each run has a budget cap')
    await expect(card).toContainText('Automations never merge or release')
    await expect(card.getByTestId('config-automations-enabled')).toBeVisible()

    // Live config switch supersedes the old restart/config.yaml copy (S-02).
    await expect(card).not.toContainText('smind stop && smind serve')
    await expect(card).not.toContainText('smind service restart')
    await expect(card).not.toContainText('config.yaml')
    await expect(card).not.toContainText('Takes effect after the daemon restarts')

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)

    await frame(page, testInfo, 's02-automations-off')
  } finally {
    try {
      await rpc.call('config.set', { key: 'automations.enabled', value: prevEnabled })
    } finally {
      fs.writeFileSync(configFile, prevConfigFile)
      rpc.close()
    }
  }
})
