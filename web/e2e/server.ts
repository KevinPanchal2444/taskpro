import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import playwright from 'playwright'
import { build } from 'vite'
import { browserName, launchOptions } from './browser'

const root = resolve(import.meta.dirname, '../..')

/** What somebody waits for, and what has come and nobody has taken yet. */
function queue() {
  const come: string[] = []
  const waiting: ((text: string) => void)[] = []
  return {
    put: (text: string) => (waiting.shift() ?? ((t: string) => come.push(t)))(text),
    take: () => (come.length ? Promise.resolve(come.shift()!) : new Promise<string>(done => waiting.push(done))),
  }
}

/**
 * Starts the real server with the built web app inside, an empty database, a mail server and a browser. A test of one of
 * the main paths begins with this, and ends with `stop`. It needs Go and Docker, as the tests of the server do.
 */
export async function start(mail: 'with mail' | 'without mail' = 'with mail') {
  const folder = mkdtempSync(join(tmpdir(), 'taskpro-e2e-'))
  const outDir = join(folder, 'web')
  process.env.NODE_ENV = 'production' // else the build would be one for development
  await build({ logLevel: 'error', build: { outDir } })
  // The program holds the web app in itself. Go takes the files from here instead of its own folder, which stays empty.
  const files = readdirSync(outDir, { recursive: true, withFileTypes: true }).filter(f => f.isFile())
  const inside = files.map(f => join(f.parentPath, f.name))
  const Replace = Object.fromEntries(inside.map(file => [join(root, 'server/internal/webapp/built', file.slice(outDir.length)), file]))
  writeFileSync(join(folder, 'overlay.json'), JSON.stringify({ Replace }))
  const program = join(folder, 'server.exe') // Windows needs the ending, Linux does not mind
  execFileSync('go', ['test', '-c', '-overlay', join(folder, 'overlay.json'), '-o', program, './server/internal/app'], { cwd: root, stdio: 'inherit' })

  const server = spawn(program, ['-test.run=^TestForBrowser$', '-test.timeout=10m'], {
    cwd: folder,
    env: { ...process.env, TASKPRO_FOR_BROWSER: mail },
    stdio: ['pipe', 'pipe', 'inherit'],
  })
  const ended = new Promise<void>(done => server.once('exit', () => done()))
  const [mails, answers] = [queue(), queue()]
  const { address, setup } = await new Promise<{ address: string; setup: string }>((ready, fail) => {
    const said: string[] = []
    createInterface(server.stdout).on('line', text => {
      if (!text.startsWith('{')) return said.push(text)
      const line = JSON.parse(text) as Record<'address' | 'setup' | 'mail' | 'answer', string>
      if (line.address) ready(line)
      if (line.mail) mails.put(line.mail)
      if (line.answer !== undefined) answers.put(line.answer)
    })
    void ended.then(() => fail(new Error(`the server did not start:\n${said.join('\n')}`)))
  })
  // Two seconds after a container has started, Linux gives its network an address, and Chrome then drops every request.
  if (process.platform === 'linux') await new Promise(done => setTimeout(done, 2_500))
  const browser = await playwright[browserName].launch(launchOptions)
  return {
    browser,
    address,
    /** What stands after # in the address of the set-up. */
    setup,
    /** The next mail: whole, and the path of the link in it. */
    async mail() {
      const text = await mails.take()
      return { text, path: /https:\/\/localhost:\d+(\/\S+)/.exec(text)![1]! }
    },
    /** Asks the database. The question stands on one line and gives one text. */
    ask(question: string) {
      const answer = answers.take()
      server.stdin.write(`${question}\n`)
      return answer
    },
    /** Ends the server and starts it again, as an update does. */
    restart() {
      return this.ask('restart')
    },
    async stop() {
      await browser.close()
      server.stdin.end()
      await ended
      rmSync(folder, { recursive: true })
    },
  }
}
