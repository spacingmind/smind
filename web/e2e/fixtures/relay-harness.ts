import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../../..')
export interface HarnessReply {
  cmd: string
  ok: boolean
  error?: string
  [key: string]: unknown
}

export async function startHarness(origin: string, windowMax = 0) {
  const dir = mkdtempSync(join(tmpdir(), 'smind-hosted-e2e-'))
  let stopping = false
  let failure: Error | undefined
  const lines: string[] = []
  let waiter: { resolve(line: string): void; reject(error: Error): void } | undefined
  let stderr = ''
  let proc: ReturnType<typeof spawn> | undefined
  async function stop() {
    const earlyFailure = failure
    stopping = true
    try {
      if (proc && proc.exitCode === null && proc.signalCode === null) {
        const exited = new Promise<void>((resolve) => proc!.once('exit', () => resolve()))
        // `quit` makes the harness exit normally and remove its relay and data temp dirs (a SIGTERM would skip its defers)
        try { proc.stdin?.write('quit\n') } catch { /* already gone */ }
        const term = setTimeout(() => proc?.kill('SIGTERM'), 4000)
        const timer = setTimeout(() => proc?.kill('SIGKILL'), 9000)
        try { await exited } finally { clearTimeout(term); clearTimeout(timer) }
      }
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
    if (earlyFailure) throw earlyFailure
  }
  function nextLine(): Promise<string> {
    if (failure) return Promise.reject(failure)
    const queued = lines.shift()
    if (queued !== undefined) return Promise.resolve(queued)
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        waiter = undefined
        reject(new Error(`devharness reply timed out: ${stderr}`))
      }, 30_000)
      waiter = {
        resolve(line) { clearTimeout(timer); resolve(line) },
        reject(error) { clearTimeout(timer); reject(error) },
      }
    })
  }
  try {
    const binary = process.env.SMIND_DEVHARNESS_BIN || join(dir, 'devharness')
    if (!process.env.SMIND_DEVHARNESS_BIN) {
      execFileSync('go', ['build', '-o', binary, './internal/relay/bridge/devharness'], {
        cwd: root, stdio: 'inherit', env: { ...process.env, GOPROXY: 'off' },
      })
    }
    proc = spawn(binary, ['-allowed-origin', origin, '-window-max', String(windowMax)], { stdio: ['pipe', 'pipe', 'pipe'], env: { ...process.env, SMIND_HOME: dir } })
    const died = (error: Error) => {
      if (stopping) return
      failure = error
      waiter?.reject(error)
      waiter = undefined
    }
    proc.once('error', died)
    proc.once('exit', (code, signal) => died(new Error(`devharness exited early (${code ?? signal}): ${stderr}`)))
    proc.stderr!.on('data', (chunk: Buffer) => { stderr = (stderr + chunk.toString()).slice(-8000) })
    createInterface({ input: proc.stdout! }).on('line', (line) => {
      if (waiter) { const pending = waiter; waiter = undefined; pending.resolve(line) }
      else lines.push(line)
    })
    let pairingUrl: string
    for (;;) {
      const line = await nextLine()
      if (line.startsWith('READY ')) { pairingUrl = line.slice(6).trim(); break }
    }
    return {
      pairingUrl,
      fragment: pairingUrl.slice(pairingUrl.indexOf('#')),
      async cmd(line: string): Promise<HarnessReply> {
        if (failure) throw failure
        proc!.stdin!.write(`${line}\n`)
        for (;;) {
          const raw = await nextLine()
          if (!raw.startsWith('{')) continue
          const reply = JSON.parse(raw) as HarnessReply
          if (!reply.ok) throw new Error(`devharness ${line}: ${reply.error}`)
          return reply
        }
      },
      stop,
    }
  } catch (error) {
    await stop().catch(() => {})
    throw error
  }
}
export type RelayHarness = Awaited<ReturnType<typeof startHarness>>
