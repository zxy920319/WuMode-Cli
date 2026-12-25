import { spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { existsSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'

const localCli = process.platform === 'win32'
  ? join(homedir(), '.local', 'bin', 'wumode.exe')
  : join(homedir(), '.local', 'bin', 'wumode')
const CLI = process.env.WUMODE_CLI || (existsSync(localCli) ? localCli : 'wumode')
const TIMEOUT_MS = 5000
const MAX_CHARS = 800

function short(text) {
  const chars = Array.from(String(text || ''))
  return chars.length <= MAX_CHARS ? chars.join('') : chars.slice(0, MAX_CHARS - 1).join('') + '…'
}

function runHook(agentId, cwd) {
  return new Promise((resolve) => {
    let settled = false
    const finish = (value) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      resolve(value)
    }
    let stdout = ''
    let stderr = ''
    let child
    try {
      child = spawn(CLI, [
        'hook', 'session-start', '--harness', 'dsh',
        '--agent-session', String(agentId), '--cwd', String(cwd),
      ], { windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] })
    } catch {
      resolve('WuMode not ready: status=unavailable; next: run wumode init manually and check the CLI path')
      return
    }
    const timer = setTimeout(() => {
      try { child.kill() } catch {}
      finish('WuMode not ready: status=timeout; next: run wumode init manually')
    }, TIMEOUT_MS)
    child.stdout.setEncoding('utf8')
    child.stderr.setEncoding('utf8')
    child.stdout.on('data', (chunk) => { stdout += chunk; if (stdout.length > 16384) stdout = stdout.slice(0, 16384) })
    child.stderr.on('data', (chunk) => { stderr += chunk; if (stderr.length > 2048) stderr = stderr.slice(0, 2048) })
    child.on('error', () => {
      finish('WuMode not ready: status=unavailable; next: run wumode init manually and check the CLI path')
    })
    child.on('close', (code) => {
      try {
        if (code !== 0) {
          finish('WuMode not ready: status=hook_failed; next: run wumode init manually')
          return
        }
        const result = JSON.parse(stdout)
        if (result && typeof result.additional_context === 'string' && result.additional_context) {
          finish(short(result.additional_context))
          return
        }
      } catch {}
      finish('WuMode not ready: status=hook_failed; next: run wumode init manually')
    })
  })
}

export function apply(ctx) {
  ctx.on('agent/created', async ({ agent }) => {
    try {
      const cwd = agent?.session?.header?.cwd
      if (!cwd) return
      const context = await runHook(agent.id, cwd)
      agent.inject({
        id: randomUUID(),
        role: 'user',
        content: [{ type: 'text', text: context }],
        source: { kind: 'wumode-session' },
      })
    } catch {
      // An onboarding hint must never make agent creation fail.
    }
  })
}
