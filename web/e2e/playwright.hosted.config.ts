import { defineConfig } from '@playwright/test'

const ci = !!process.env.CI
const executablePath = process.env.PW_CHROMIUM_PATH
const project = (name: string, width: number, colorScheme: 'light' | 'dark') => ({
  name,
  use: { viewport: { width, height: width === 390 ? 844 : 800 }, colorScheme, ...(width === 390 ? { hasTouch: true } : {}) },
})
const projects = [project('light-1280', 1280, 'light'), project('dark-390', 390, 'dark')]
if (process.env.E2E_FULL === '1') projects.push(project('dark-1280', 1280, 'dark'), project('light-390', 390, 'light'))

export default defineConfig({
  testDir: './specs-hosted',
  workers: 1,
  retries: ci ? 1 : 0,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  reporter: [['list']],
  use: {
    baseURL: 'http://127.0.0.1:4174',
    ignoreHTTPSErrors: true,
    actionTimeout: 7_000,
    trace: ci ? 'on-first-retry' : 'off',
    screenshot: 'only-on-failure',
    launchOptions: {
      ...(executablePath ? { executablePath } : {}),
      // The native getUserMedia path remains real; the test browser supplies a virtual camera.
      args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'],
    },
  },
  webServer: {
    command: 'bun run --cwd ../packages/ui build:hosted && bun run --cwd ../packages/ui preview:hosted -- --port 4174 --strictPort',
    url: 'http://127.0.0.1:4174',
    reuseExistingServer: false,
    timeout: 240_000,
  },
  projects,
})
