import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { type Page, type TestInfo } from '@playwright/test'
import { type App, expect, test } from '../fixtures/test'

// Settings -> Appearance -> Custom themes (#1157):
// Covers importing smind-native JSON themes and Warp .yaml/.yml themes, validation results (supported + unsupported),
// missing light/dark scheme fallback notes, preview tiles, selecting, disabling, removing, and exporting.
// Frames are written only when CUSTOM_THEME_FRAMES_DIR is set; every frame also checks horizontal overflow.

const HERE = path.dirname(fileURLToPath(import.meta.url))
const CANONICAL_TOKENS: string[] = JSON.parse(
  fs.readFileSync(path.resolve(HERE, '../../../internal/plugins/themetokens.json'), 'utf8'),
)

function buildSchemeTokens(base: Record<string, string>, fallbackBg: string, fallbackFg: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const token of CANONICAL_TOKENS) {
    if (base[token]) {
      out[token] = base[token]
    } else if (token.includes('foreground') || token.includes('fg') || token.includes('cursor')) {
      out[token] = fallbackFg
    } else {
      out[token] = fallbackBg
    }
  }
  return out
}

const SOLSTICE_LIGHT = buildSchemeTokens(
  {
    '--background': '#f7f4ee',
    '--foreground': '#1f2328',
    '--foreground-muted': '#57606a',
    '--foreground-subtle': '#6e7781',
    '--foreground-subtlest': '#8c959f',
    '--foreground-inverse': '#ffffff',
    '--card': '#ffffff',
    '--card-foreground': '#1f2328',
    '--card-border': '#d8d2c5',
    '--card-selected': '#ece6d9',
    '--popover': '#ffffff',
    '--popover-foreground': '#1f2328',
    '--popover-border': '#d8d2c5',
    '--popover-header': '#f1ece2',
    '--primary': '#2563eb',
    '--primary-foreground': '#ffffff',
    '--secondary': '#ebe5d8',
    '--secondary-foreground': '#1f2328',
    '--muted': '#ebe5d8',
    '--muted-foreground': '#57606a',
    '--accent': '#d97706',
    '--accent-foreground': '#ffffff',
    '--destructive': '#dc2626',
    '--destructive-foreground': '#ffffff',
    '--success': '#15803d',
    '--success-foreground': '#ffffff',
    '--warning': '#b45309',
    '--warning-foreground': '#ffffff',
    '--border': '#d8d2c5',
    '--border-hover': '#bfb7a5',
    '--input': '#d8d2c5',
    '--input-bg': '#ffffff',
    '--input-bg-focused': '#ffffff',
    '--input-border': '#d8d2c5',
    '--input-border-hover': '#bfb7a5',
    '--input-border-focused': '#2563eb',
    '--ring': '#2563eb',
    '--header': '#f1ece2',
    '--panel': '#f1ece2',
    '--surface': '#f1ece2',
    '--surface-hover': '#e8e1d2',
    '--hover': '#e8e1d2',
    '--selected': '#e3dbc9',
    '--sidebar': '#efeae0',
    '--sidebar-foreground': '#1f2328',
    '--sidebar-border': '#d8d2c5',
    '--sidebar-accent': '#e3dbc9',
    '--sidebar-accent-foreground': '#1f2328',
    '--sidebar-primary': '#2563eb',
    '--sidebar-primary-foreground': '#ffffff',
    '--sidebar-ring': '#2563eb',
  },
  '#f7f4ee',
  '#1f2328',
)

const SOLSTICE_DARK = buildSchemeTokens(
  {
    '--background': '#10151c',
    '--foreground': '#e6edf3',
    '--foreground-muted': '#9da7b3',
    '--foreground-subtle': '#8b949e',
    '--foreground-subtlest': '#6e7681',
    '--foreground-inverse': '#10151c',
    '--card': '#161d27',
    '--card-foreground': '#e6edf3',
    '--card-border': '#2b3544',
    '--card-selected': '#202a38',
    '--popover': '#161d27',
    '--popover-foreground': '#e6edf3',
    '--popover-border': '#2b3544',
    '--popover-header': '#1b2430',
    '--primary': '#58a6ff',
    '--primary-foreground': '#0d1117',
    '--secondary': '#1f2937',
    '--secondary-foreground': '#e6edf3',
    '--muted': '#1f2937',
    '--muted-foreground': '#9da7b3',
    '--accent': '#f0883e',
    '--accent-foreground': '#0d1117',
    '--destructive': '#f85149',
    '--destructive-foreground': '#ffffff',
    '--success': '#3fb950',
    '--success-foreground': '#0d1117',
    '--warning': '#d29922',
    '--warning-foreground': '#0d1117',
    '--border': '#2b3544',
    '--border-hover': '#3d4b60',
    '--input': '#2b3544',
    '--input-bg': '#161d27',
    '--input-bg-focused': '#161d27',
    '--input-border': '#2b3544',
    '--input-border-hover': '#3d4b60',
    '--input-border-focused': '#58a6ff',
    '--ring': '#58a6ff',
    '--header': '#141b24',
    '--panel': '#141b24',
    '--surface': '#161d27',
    '--surface-hover': '#202a38',
    '--hover': '#202a38',
    '--selected': '#223044',
    '--sidebar': '#0d1219',
    '--sidebar-foreground': '#e6edf3',
    '--sidebar-border': '#2b3544',
    '--sidebar-accent': '#1f2937',
    '--sidebar-accent-foreground': '#e6edf3',
    '--sidebar-primary': '#58a6ff',
    '--sidebar-primary-foreground': '#0d1117',
    '--sidebar-ring': '#58a6ff',
  },
  '#10151c',
  '#e6edf3',
)

const SOLSTICE_JSON = JSON.stringify(
  {
    smindTheme: 1,
    id: 'solstice',
    label: 'Solstice',
    light: SOLSTICE_LIGHT,
    dark: SOLSTICE_DARK,
  },
  null,
  2,
)

const WARP_NIGHT_OWL_YAML = `# Warp dark theme
name: Night Owl
accent: '#7fdbca'
background: '#011627'
foreground: '#d6deeb'
details: darker
terminal_colors:
  normal:
    black: '#011627'
    red: '#ef5350'
    green: '#22da6e'
    yellow: '#addb67'
    blue: '#82aaff'
    magenta: '#c792ea'
    cyan: '#21c7a8'
    white: '#ffffff'
  bright:
    black: '#575656'
    red: '#ef5350'
    green: '#22da6e'
    yellow: '#ffeb95'
    blue: '#82aaff'
    magenta: '#c792ea'
    cyan: '#7fdbca'
    white: '#ffffff'
`

const WARP_MORNING_PAPER_YML = `# Warp light theme
name: Morning Paper
accent: '#0969da'
background: '#fbfaf7'
foreground: '#24292f'
details: lighter
terminal_colors:
  normal:
    black: '#24292f'
    red: '#cf222e'
    green: '#1a7f37'
    yellow: '#9a6700'
    blue: '#0969da'
    magenta: '#8250df'
    cyan: '#1b7c83'
    white: '#6e7781'
  bright:
    black: '#57606a'
    red: '#a40e26'
    green: '#2da44e'
    yellow: '#bf8700'
    blue: '#218bff'
    magenta: '#a475f9'
    cyan: '#3192aa'
    white: '#8c959f'
`

const INVALID_JSON = JSON.stringify({
  id: 'broken',
  light: {
    '--background': 'url(https://example.com/x.png)',
  },
})

function uploadPayload(name: string, content: string, mimeType = 'application/json') {
  return { name, mimeType, buffer: Buffer.from(content, 'utf8') }
}

/** True when neither the document nor the Appearance section nor any scrolling ancestor overflows sideways. */
const noSideScroll = (page: Page) =>
  page.evaluate(() => {
    const section = document.querySelector('[data-testid="settings-section-appearance"]') as HTMLElement | null
    if (!section) return false
    for (let el: HTMLElement | null = section; el; el = el.parentElement) {
      if (el.scrollWidth > el.clientWidth + 1) return false
    }
    return document.documentElement.scrollWidth <= document.documentElement.clientWidth
  })

async function captureFrame(page: Page, testInfo: TestInfo, name: string, anchorTestId = 'settings-imported-themes') {
  expect(await noSideScroll(page), `${name}: Appearance section does not scroll sideways`).toBe(true)
  const dir = process.env.CUSTOM_THEME_FRAMES_DIR
  if (!dir) return
  fs.mkdirSync(dir, { recursive: true })
  const vp = page.viewportSize() as { width: number; height: number }
  const anchor = page.getByTestId(anchorTestId)
  await anchor.scrollIntoViewIfNeeded()
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r(0)))))
  await page.screenshot({ path: path.join(dir, `${name}-${testInfo.project.name}.png`) })
  await page.setViewportSize(vp)
}

async function openAppearance(app: App) {
  await app.openApp()
  await app.page.evaluate(() =>
    window.dispatchEvent(new CustomEvent('smind:open-settings', { detail: { sectionId: 'appearance' } })),
  )
  await expect(app.page.getByTestId('settings-section-appearance')).toBeVisible()
  await expect(app.page.getByTestId('settings-imported-themes')).toBeVisible()
  await app.page.evaluate(() =>
    Promise.all(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  )
}

test('CT-01 import smind JSON and Warp YAML themes, validate results, fallback note, manage and export', async ({ app }, testInfo) => {
  const { page } = app
  const isDark = testInfo.project.use.colorScheme === 'dark'

  await openAppearance(app)
  await expect(page.getByTestId('imported-theme-export')).toBeDisabled()

  // 1. Import valid smind JSON (light+dark), dark-only Warp .yaml, light-only Warp .yml, and an invalid JSON file.
  const fileInput = page.getByTestId('imported-theme-file-input')
  await fileInput.setInputFiles([
    uploadPayload('solstice.json', SOLSTICE_JSON, 'application/json'),
    uploadPayload('night_owl.yaml', WARP_NIGHT_OWL_YAML, 'text/yaml'),
    uploadPayload('morning_paper.yml', WARP_MORNING_PAPER_YML, 'text/yaml'),
    uploadPayload('broken.json', INVALID_JSON, 'application/json'),
  ])

  // Verify validation results list: 3 supported, 1 unsupported with reason.
  const results = page.getByTestId('imported-theme-result')
  await expect(results).toHaveCount(4)
  await expect(results.nth(0)).toHaveAttribute('data-supported', 'true')
  await expect(results.nth(0)).toContainText('Supported')
  await expect(results.nth(0)).toContainText('Solstice')
  await expect(results.nth(1)).toHaveAttribute('data-supported', 'true')
  await expect(results.nth(1)).toContainText('Night Owl')
  await expect(results.nth(1)).toContainText('No light variant: the default light theme stays.')
  await expect(results.nth(2)).toHaveAttribute('data-supported', 'true')
  await expect(results.nth(2)).toContainText('Morning Paper')
  await expect(results.nth(2)).toContainText('No dark variant: the default dark theme stays.')
  await expect(results.nth(3)).toHaveAttribute('data-supported', 'false')
  await expect(results.nth(3)).toContainText('Unsupported')
  await expect(results.nth(3)).toContainText('broken.json')
  await expect(results.nth(3)).toContainText('missing')

  // Verify imported theme rows and preview tiles.
  await expect(page.getByTestId('imported-theme-solstice')).toBeVisible()
  await expect(page.getByTestId('imported-theme-preview-solstice-light')).toBeVisible()
  await expect(page.getByTestId('imported-theme-preview-solstice-dark')).toBeVisible()
  await expect(page.getByTestId('imported-theme-night-owl')).toContainText('No light variant: the default light theme stays.')
  await expect(page.getByTestId('imported-theme-preview-night-owl-light')).toHaveText('light')
  await expect(page.getByTestId('imported-theme-morning-paper')).toContainText('No dark variant: the default dark theme stays.')
  await expect(page.getByTestId('imported-theme-preview-morning-paper-dark')).toHaveText('dark')

  // Verify the theme picker appeared with all 3 enabled imported themes.
  await expect(page.getByTestId('settings-plugin-themes')).toBeVisible()
  await expect(page.getByTestId('settings-plugin-theme-@imported:solstice')).toBeVisible()
  await expect(page.getByTestId('settings-plugin-theme-@imported:night-owl')).toBeVisible()
  await expect(page.getByTestId('settings-plugin-theme-@imported:morning-paper')).toBeVisible()

  await captureFrame(page, testInfo, '01-import-validation')

  // 2. Select the theme missing the active scheme to verify the fallback note in the picker.
  const mismatchedId = isDark ? 'morning-paper' : 'night-owl'
  const mismatchedLabel = isDark ? 'Morning Paper' : 'Night Owl'
  const activeScheme = isDark ? 'dark' : 'light'

  await page.getByTestId(`imported-theme-use-${mismatchedId}`).click()
  await expect(page.getByTestId(`imported-theme-${mismatchedId}`)).toContainText('In use')
  await expect(page.getByTestId('settings-plugin-theme-note')).toHaveText(
    `${mismatchedLabel} has no ${activeScheme} variant, so the default ${activeScheme} theme stays.`,
  )
  // Default theme stays applied (no --background override on <html>).
  const fallbackBg = await page.evaluate(() => document.documentElement.style.getPropertyValue('--background'))
  expect(fallbackBg).toBe('')
  await expect(page.getByTestId('imported-theme-export')).toBeEnabled()

  await captureFrame(page, testInfo, '02-fallback-note', 'settings-plugin-themes')

  // 3. Select Solstice (has both light and dark) via the picker and verify its tokens apply to the page.
  await page.getByTestId('settings-plugin-theme-@imported:solstice').click()
  await expect(page.getByTestId('settings-plugin-theme-note')).toHaveCount(0)
  await expect(page.getByTestId('imported-theme-solstice')).toContainText('In use')
  const expectedBg = isDark ? SOLSTICE_DARK['--background'] : SOLSTICE_LIGHT['--background']
  await expect
    .poll(() => page.evaluate(() => document.documentElement.style.getPropertyValue('--background')))
    .toBe(expectedBg)

  // 4. Export the current theme and verify the downloaded JSON file.
  const downloadPromise = page.waitForEvent('download')
  await page.getByTestId('imported-theme-export').click()
  const download = await downloadPromise
  expect(download.suggestedFilename()).toBe('solstice.smind-theme.json')
  const downloadPath = await download.path()
  expect(downloadPath).toBeTruthy()
  const exported = JSON.parse(fs.readFileSync(downloadPath!, 'utf8'))
  expect(exported.smindTheme).toBe(1)
  expect(exported.id).toBe('solstice')
  expect(exported.label).toBe('Solstice')
  expect(exported.light['--background']).toBe(SOLSTICE_LIGHT['--background'])
  expect(exported.dark['--background']).toBe(SOLSTICE_DARK['--background'])

  // 5. Disable Night Owl and verify it disappears from the picker and its Use button is disabled.
  await page.getByTestId('imported-theme-enabled-night-owl').click()
  await expect(page.getByTestId('imported-theme-enabled-night-owl')).toHaveAttribute('aria-checked', 'false')
  await expect(page.getByTestId('imported-theme-use-night-owl')).toBeDisabled()
  await expect(page.getByTestId('settings-plugin-theme-@imported:night-owl')).toHaveCount(0)

  // Focus the Export button to verify visible focus ring in the captured frame.
  await page.getByTestId('imported-theme-export').focus()
  await captureFrame(page, testInfo, '03-active-and-managed')

  // 6. Disable Solstice (the active theme) -> reverts to default theme; then remove all imported themes.
  await page.getByTestId('imported-theme-enabled-solstice').click()
  await expect
    .poll(() => page.evaluate(() => document.documentElement.style.getPropertyValue('--background')))
    .toBe('')
  await expect(page.getByTestId('imported-theme-export')).toBeDisabled()

  await page.getByTestId('imported-theme-remove-solstice').click()
  await page.getByTestId('imported-theme-remove-night-owl').click()
  await page.getByTestId('imported-theme-remove-morning-paper').click()

  await expect(page.getByTestId('imported-theme-solstice')).toHaveCount(0)
  await expect(page.getByTestId('imported-theme-night-owl')).toHaveCount(0)
  await expect(page.getByTestId('imported-theme-morning-paper')).toHaveCount(0)
  await expect(page.getByTestId('settings-plugin-themes')).toHaveCount(0)
})
