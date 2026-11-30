import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test, type Page, type TestInfo } from '@playwright/test'
import { startHarness, type RelayHarness } from '../fixtures/relay-harness'

const origin = 'http://127.0.0.1:4174'
let harness: RelayHarness

test.beforeEach(async () => { harness = await startHarness(origin) })
test.afterEach(async () => { await harness?.stop() })

function offer() {
  const payload = new URLSearchParams(harness.fragment.slice(1)).get('offer')!
  return JSON.parse(Buffer.from(payload, 'base64url').toString()) as { relay: string; fp: string; sec: string }
}
async function frame(page: Page, info: TestInfo, state: string) {
  const dir = process.env.HOSTED_FRAMES_DIR
  if (!dir) return
  mkdirSync(dir, { recursive: true })
  await page.screenshot({ path: join(dir, `${info.project.name}-${state}.png`) })
}
async function openOffer(page: Page) {
  await page.goto(`/${harness.fragment}`)
  await expect(page.getByTestId('pair-summary')).toBeVisible()
}
const shell = (page: Page) => page.getByTestId('app-header').first()
async function connected(page: Page) {
  await expect(shell(page)).toBeVisible()
  await expect(page.getByTestId('app-connection-status').filter({ hasText: 'Connected to daemon' }).first()).toBeAttached()
}
async function pair(page: Page, info: TestInfo, frames = false) {
  await openOffer(page)
  // No pairing window is open (windowMax 0), so the daemon holds the new device as pending until approved.
  await page.getByTestId('pair-submit').click()
  await expect(page.getByTestId('relay-status')).toBeVisible()
  const command = page.getByTestId('relay-pending-command')
  await expect(command).toHaveText(/^smind relay devices approve \S+$/)
  const id = (await command.innerText()).split(' ').at(-1)!
  if (frames) await frame(page, info, 'pending')
  await harness.cmd(`approve ${id}`)
  await connected(page)
  if (frames) await frame(page, info, 'connected')
  return id
}

test('HW-01 pair screen is shown when nothing is paired', async ({ page }, info) => {
  await page.goto('/')
  await expect(page.getByTestId('pair-screen')).toBeVisible()
  await expect(page.getByTestId('pair-disclosure')).toBeVisible()
  // the deployed bytes name themselves: bundle-sha256.txt is served next to the bundle
  await expect(page.getByTestId('pair-disclosure')).toContainText(/\(build [0-9a-f]{12}\)/)
  await expect(page.getByTestId('pair-link')).toHaveValue('')
  expect(new URL(page.url()).hash).toBe('')
  await frame(page, info, 'pairing-empty')
})

test('HW-02 a pairing link in the address pre-fills the pair screen, shows relay and fingerprint, and the address is scrubbed', async ({ page }, info) => {
  await openOffer(page)
  const summary = page.getByTestId('pair-summary')
  await expect(summary).toContainText(offer().relay)
  await expect(summary).toContainText(offer().fp.match(/.{1,4}/g)!.join(' '))
  expect(page.url()).not.toContain('offer')
  // The controller preserves the offer as a full URL using the current page origin.
  await expect(page.getByTestId('pair-link')).toHaveValue(`${origin}/${harness.fragment}`)
  await frame(page, info, 'pairing-link')
})

test('HW-03 an invalid link says so', async ({ page }, info) => {
  await page.goto('/')
  await page.getByTestId('pair-link').fill('not a pairing link')
  await expect(page.getByTestId('pair-invalid')).toHaveText('This is not a valid pairing link.')
  await expect(page.getByTestId('pair-submit')).toBeDisabled()
  await frame(page, info, 'pairing-invalid')
})

test('HW-04 an unsupported browser cannot pair', async ({ page }, info) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, 'indexedDB', { value: undefined })
    Object.defineProperty(Crypto.prototype, 'subtle', { get: () => undefined })
  })
  await page.goto('/')
  await expect(page.getByTestId('pair-unsupported')).toBeVisible()
  await expect(page.getByTestId('pair-submit')).toHaveCount(0)
  await frame(page, info, 'unsupported')
})

test('HW-05 pair, wait for approval, approve on the daemon, and the app opens', async ({ page }, info) => {
  await pair(page, info, true)
  const storage = await page.evaluate(() => [JSON.stringify(localStorage), JSON.stringify(sessionStorage), document.cookie])
  const secret = offer().sec
  for (const value of storage) {
    expect(value).not.toContain(secret)
    expect(value).not.toContain(Buffer.from(secret, 'base64url').toString('hex'))
    expect(value).not.toContain('offer')
    expect(value).not.toMatch(/[A-Za-z0-9_\-/+]{43,}={0,2}/)
  }
})

test('HW-06 a restarted relay: the app recovers in place and the device is connected again', async ({ page }, info) => {
  const id = await pair(page, info)
  const streams: string[] = []
  page.on('websocket', (socket) => streams.push(socket.url()))
  const originalShell = await shell(page).elementHandle()
  await harness.cmd('relay-stop')
  const card = page.getByTestId('relay-reconnect-overlay')
  await expect(card).toBeVisible()
  await expect(card).toContainText('Reconnecting')
  await frame(page, info, 'reconnecting')
  await harness.cmd('relay-restart')
  await expect(card).toHaveCount(0)
  expect(await shell(page).evaluate((node, original) => node === original, originalShell)).toBe(true)
  await expect(shell(page)).toBeVisible()
  await expect.poll(async () => {
    const reply = await harness.cmd('list')
    return (reply.devices as Array<{ id: string; connected: boolean }>).find((device) => device.id === id)?.connected
  }).toBe(true)
  await expect.poll(() => streams.some((url) => url.includes('/relay.v1.Relay/OpenData'))).toBe(true)
  await connected(page)
})

test('HW-07 a revoked device sees the removed card and can pair again', async ({ page }, info) => {
  const id = await pair(page, info)
  await harness.cmd(`revoke ${id}`)
  await expect(page.getByTestId('relay-status')).toContainText('This browser was removed')
  await expect(page.getByTestId('relay-repair')).toBeVisible()
  await frame(page, info, 'revoked')
  await page.getByTestId('relay-repair').click()
  await expect(page.getByTestId('pair-screen')).toBeVisible()
  await frame(page, info, 'repair')
})

test('HW-08 an evicted key shows the pairing-key-missing flow', async ({ page }, info) => {
  await pair(page, info)
  await page.evaluate(() => new Promise<void>((resolve, reject) => {
    const request = indexedDB.open('smind-relay')
    request.onerror = () => reject(request.error)
    request.onsuccess = () => {
      const db = request.result
      const tx = db.transaction('identity', 'readwrite')
      tx.objectStore('identity').delete('device')
      tx.oncomplete = () => { db.close(); resolve() }
      tx.onabort = () => { db.close(); reject(tx.error) }
    }
  }))
  await page.reload()
  await expect(page.getByTestId('pair-screen')).toContainText("This browser's pairing key is gone")
  await frame(page, info, 'evicted')
})

test('HW-09 the page makes no request to any host other than the relay and itself', async ({ page }, info) => {
  const requests: string[] = []
  const sockets: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  page.on('websocket', (socket) => sockets.push(socket.url()))
  await pair(page, info)
  const relay = new URL(offer().relay).origin
  expect(requests.some((url) => new URL(url).origin === relay)).toBe(true)
  expect(requests.filter((url) => ![origin, relay].includes(new URL(url).origin))).toEqual([])
  expect(sockets.filter((url) => ![new URL(origin).host, new URL(relay).host].includes(new URL(url).host))).toEqual([])
  expect(requests.filter((url) => new URL(url).pathname === '/api/token')).toEqual([])
})


test('HW-10 camera scanning uses window BarcodeDetector and releases the stream', async ({ page }, info) => {
  const link = `${origin}/${harness.fragment}`
  await page.addInitScript((value) => {
    const state = { mediaCalls: 0, detections: 0, actualVideo: false, streams: [] as MediaStream[] }
    Object.assign(window, { qrTestState: state })
    const native = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
    navigator.mediaDevices.getUserMedia = async (constraints) => {
      state.mediaCalls++
      const stream = await native(constraints)
      state.streams.push(stream)
      return stream
    }
    Object.defineProperty(window, 'BarcodeDetector', { configurable: true, value: class {
      async detect(video: HTMLVideoElement) {
        state.detections++
        state.actualVideo = video instanceof HTMLVideoElement && video.srcObject instanceof MediaStream && video.readyState >= 2
        if (!state.actualVideo) throw new Error('scanner did not use the camera video')
        return [{ rawValue: value }]
      }
    } })
  }, link)
  await page.goto('/')
  await expect(page.getByTestId('pair-screen')).toBeVisible()
  const state = () => page.evaluate(() => (window as unknown as { qrTestState: { mediaCalls: number; detections: number; actualVideo: boolean } }).qrTestState)
  expect((await state()).mediaCalls).toBe(0)
  await page.getByRole('button', { name: 'Scan QR code' }).click()
  await expect(page.getByTestId('pair-link')).toHaveValue(link)
  await expect(page.getByTestId('pair-summary')).toContainText(offer().relay)
  expect(await state()).toMatchObject({ mediaCalls: 1, actualVideo: true })
  expect((await state()).detections).toBeGreaterThan(0)
  expect(await page.evaluate(() => {
    const state = (window as unknown as { qrTestState: { streams: MediaStream[] } }).qrTestState
    return state.streams.every((stream) => stream.getTracks().every((track) => track.readyState === 'ended'))
  })).toBe(true)
  await expect(page.getByTestId('pair-camera-dialog')).toHaveCount(0)
  await expect(page.getByTestId('pair-disclosure')).toBeVisible()
  await frame(page, info, 'camera-scanned')
  // Scan fills the offer for confirmation; only this explicit action starts pairing.
  await page.getByTestId('pair-submit').click()
  const command = page.getByTestId('relay-pending-command')
  await expect(command).toHaveText(/^smind relay devices approve \S+$/)
  await harness.cmd(`approve ${(await command.innerText()).split(' ').at(-1)!}`)
  await connected(page)
})

test('HW-11 unsupported scanner offers paste without requesting a camera', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, 'BarcodeDetector', { configurable: true, value: undefined })
    Object.assign(window, { cameraRequestCount: 0 })
    navigator.mediaDevices.getUserMedia = async () => {
      const state = window as unknown as { cameraRequestCount: number }
      state.cameraRequestCount++
      throw new Error('unexpected camera request')
    }
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Scan QR code' }).click()
  await expect(page.getByText(/Paste the link instead/)).toBeVisible()
  await expect(page.getByTestId('pair-camera-dialog')).toHaveCount(0)
  expect(await page.evaluate(() => (window as unknown as { cameraRequestCount: number }).cameraRequestCount)).toBe(0)
})
