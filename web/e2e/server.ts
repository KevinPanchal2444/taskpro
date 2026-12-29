import { spawn } from 'node:child_process'
import { createInterface } from 'node:readline'
import playwright from 'playwright'
import { inject } from 'vitest'
import { browserName, launchOptions } from './browser'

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
 * Starts the real server with an empty database, a mail server and a browser. A test of one of the main paths begins with
 * this, and ends with `stop`.
 */
export async function start(mail: 'with mail' | 'without mail' = 'with mail') {
  const server = spawn(inject('program'), ['-test.run=^TestForBrowser$', '-test.timeout=10m'], {
    env: { ...process.env, TASKPRO_FOR_BROWSER: mail, TASKPRO_TEST_DB: inject('database') },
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
    },
  }
}
