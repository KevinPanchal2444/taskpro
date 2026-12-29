import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { build } from 'vite'
import type { TestProject } from 'vitest/node'

const root = resolve(import.meta.dirname, '../..')

declare module 'vitest' {
  export interface ProvidedContext {
    /** The server with the web app inside. */
    program: string
    /** Where the database for all tests is. Each server makes one of its own there. */
    database: string
  }
}

/**
 * What all files of tests share, made once before the first of them: the server with the built web app inside, and
 * PostgreSQL in a container. It needs Go and Docker, as the tests of the server do.
 */
export default async function once({ provide }: TestProject) {
  // Vitest calls this for each of the projects that need it.
  const all = globalThis as { onceForAll?: ReturnType<typeof make> }
  const { program, database, stop } = await (all.onceForAll ??= make())
  provide('program', program)
  provide('database', database)
  return stop
}

async function make() {
  const folder = mkdtempSync(join(tmpdir(), 'taskpro-e2e-'))
  const outDir = join(folder, 'web')
  const old = process.env.NODE_ENV
  process.env.NODE_ENV = 'production' // else the build would be one for development
  await build({ logLevel: 'error', build: { outDir } })
  process.env.NODE_ENV = old
  // The program holds the web app in itself. Go takes the files from here instead of its own folder, which stays empty.
  const files = readdirSync(outDir, { recursive: true, withFileTypes: true }).filter(f => f.isFile())
  const inside = files.map(f => join(f.parentPath, f.name))
  const Replace = Object.fromEntries(inside.map(file => [join(root, 'server/internal/webapp/built', file.slice(outDir.length)), file]))
  writeFileSync(join(folder, 'overlay.json'), JSON.stringify({ Replace }))
  const program = join(folder, 'server.exe') // Windows needs the ending, Linux does not mind
  execFileSync('go', ['test', '-c', '-overlay', join(folder, 'overlay.json'), '-o', program, './server/internal/app'], { cwd: root, stdio: 'inherit' })

  const database = spawn(program, ['-test.run=^TestForBrowser$', '-test.timeout=30m'], { cwd: folder, env: { ...process.env, TASKPRO_FOR_BROWSER: 'database' }, stdio: ['pipe', 'pipe', 'inherit'] })
  const ended = new Promise<void>(done => database.once('exit', () => done()))
  const address = await new Promise<string>((ready, fail) => {
    const said: string[] = []
    createInterface(database.stdout).on('line', text => (text.startsWith('{') ? ready((JSON.parse(text) as { address: string }).address) : said.push(text)))
    void ended.then(() => fail(new Error(`the database did not start:\n${said.join('\n')}`)))
  })
  // Two seconds after a container has started, Linux gives its network an address, and Chrome then drops every request.
  if (process.platform === 'linux') await new Promise(done => setTimeout(done, 2_500))
  const stop = async () => {
    database.stdin.end()
    await ended
    rmSync(folder, { recursive: true, force: true })
  }
  return { program, database: address, stop }
}
