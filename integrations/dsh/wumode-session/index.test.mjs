import test from 'node:test'
import assert from 'node:assert/strict'
import cp from 'node:child_process'
import { syncBuiltinESMExports } from 'node:module'
import { EventEmitter } from 'node:events'
import { PassThrough } from 'node:stream'

test('DSH isolates sessions, skips unbound hosts and survives missing CLI and timeout', async t => {
  const calls = []
  const saved = process.env.WUMODE_CLI
  process.env.WUMODE_CLI = 'fixture-only'
  const original = cp.spawn
  t.after(() => {
    cp.spawn = original
    syncBuiltinESMExports()
    if (saved === undefined) delete process.env.WUMODE_CLI
    else process.env.WUMODE_CLI = saved
  })
  cp.spawn = (exe, args) => {
    assert.equal(exe, 'fixture-only')
    const id = args[args.indexOf('--agent-session') + 1]
    calls.push(id)
    const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), kill() {} })
    queueMicrotask(() => {
      if (id === 'missing') return child.emit('error', Error('not found'))
      if (id === 'timeout') return
      child.stdout.write(JSON.stringify({ additional_context: id }))
      child.emit('close', 0)
    })
    return child
  }
  syncBuiltinESMExports()
  const { apply } = await import('./index.js')
  let created
  apply({ on(event, cb) { assert.equal(event, 'agent/created'); created = cb } })
  async function run(id, cwd) {
    let message
    await created({ agent: { id, session: { header: { cwd } }, inject(m) { message = m.content[0].text } } })
    return message
  }
  assert.equal(await run('skip'), undefined)
  assert.deepEqual(await Promise.all([run('one','a'),run('two','b')]), ['one','two'])
  assert.match(await run('missing','c'), /unavailable/)
  assert.match(await run('timeout','d'), /timeout/)
  assert.deepEqual(calls, ['one','two','missing','timeout'])
})
