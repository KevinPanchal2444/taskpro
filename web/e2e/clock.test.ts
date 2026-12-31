import { createHash, X509Certificate } from 'node:crypto'
import { connect } from 'node:tls'
import { chromium } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { browserName, launchOptions } from './browser'
import { patient } from './look'
import { filled, type Filled } from './filled'

// What watches the clock runs alone, after all other tests: beside them it would measure how busy the computer is.
let server: Filled
beforeAll(async () => {
  server = await filled()
  const inWorkspace = `from workspaces w, projects p where p.workspace_id = w.id and p.key = 'BOARD'`
  await server.put(`insert into projects (workspace_id, key, name, visibility, created_by) select id, 'BOARD', 'Board', 'workspace', (select id from auth.users where name = 'Ann Lee') from workspaces`)
  await server.put(`insert into statuses (workspace_id, project_id, name, category, color, position) select w.id, p.id, 'Step ' || n, 'todo', 'blue', n + 10 ${inWorkspace.replace('from', 'from generate_series(1, 10) n,')}`)
  await server.put(`insert into labels (workspace_id, name, color) select id, 'Label ' || n, 'green' from workspaces, generate_series(1, 5) n`)
  await server.put(
    `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, assignee_id, due_date, rank, created_by)
      select w.id, p.id, row_number() over (), (select id from task_types t where t.workspace_id = w.id and is_default), s.id, 'Check the valves of pump ' || n || ' before the winter, and write down what is worn',
        n % 5, case when n % 3 > 0 then (select id from auth.users where name = 'Bob Ray') end, date '2026-01-01' + n * 20, 'm' || lpad(n::text, 4, '0'), (select id from auth.users where name = 'Ann Lee')
      ${inWorkspace.replace('from', 'from statuses s, generate_series(1, 50) n,')} and s.project_id = p.id and s.name like 'Step %'`,
  )
  await server.put(`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.workspace_id, t.project_id, t.id, l.id from tasks t, labels l, projects p where p.id = t.project_id and p.key = 'BOARD' and l.name in (select 'Label ' || n from generate_series(1, t.number % 4) n)`)
}, 60_000)
afterAll(() => server?.stop())

test('500 cards are drawn within half a second, and one of them follows the hand', { timeout: 60_000 }, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door')
  await page.setViewportSize({ width: 1920, height: 1080 })
  await page.goto('/w/blue-door/projects')
  // In the page itself, because what asks from outside comes later. From the answer of the server until they are on the screen.
  const link = page.getByRole('main').getByRole('link', { name: 'Board' })
  const drawn = await link.evaluate(async (link: HTMLElement) => {
    const painted = new Promise<number>(done => {
      const all = document.getElementsByTagName('li')
      const watch = new MutationObserver(() => {
        if ([...all].filter(li => li.dataset.card).length < 500) return
        watch.disconnect()
        requestAnimationFrame(() => setTimeout(() => done(performance.now())))
      })
      watch.observe(document.body, { subtree: true, childList: true })
    })
    link.click()
    const at = await painted
    const board = performance.getEntriesByType('resource').findLast(e => e.name.endsWith('/tasks/board')) as PerformanceResourceTiming
    return Math.round(at - board.responseEnd)
  })
  const card = page.locator('[data-card]').nth(1)
  const { x, y } = (await card.boundingBox())!
  await page.mouse.move(x + 30, y + 30)
  await page.mouse.down()
  await page.evaluate(() => {
    const frames: number[] = ((window as unknown as { frames: number[] }).frames = [])
    const next = (at: number) => frames.push(at) && requestAnimationFrame(next)
    requestAnimationFrame(next)
  })
  for (let step = 1; step <= 120; step++) await page.mouse.move(x + 30 + step * 10, y + 30 + (step % 40) * 15)
  const waits = await page.evaluate(() => (window as unknown as { frames: number[] }).frames.map((at, i, all) => at - (all[i - 1] ?? at)).sort((a, b) => a - b))
  await page.keyboard.press('Escape')
  await page.mouse.up()
  // The machines of GitHub are shared, and nobody looks at them.
  const slower = process.env.CI ? 4 : 1
  expect(drawn).toBeLessThan(500 * slower)
  // Two frames of a usual screen. WebKit needs up to 200 ms there to draw the board anew when the card takes another place,
  // which says little about Safari on a Mac.
  expect(waits[Math.floor(waits.length * 0.95)]).toBeLessThan(browserName === 'webkit' ? 400 : 34 * slower)
})

/** What makes the browser trust our certificate. From a server that it does not trust it keeps no script for the next visit. */
const trusted = () =>
  new Promise<string>((done, fail) => {
    const to = connect({ port: Number(new URL(server.address).port), host: 'localhost', rejectUnauthorized: false }, () => {
      const key = new X509Certificate(to.getPeerCertificate().raw).publicKey.export({ type: 'spki', format: 'der' })
      to.end()
      done(`--ignore-certificate-errors-spki-list=${createHash('sha256').update(key).digest('base64')}`)
    }).on('error', fail)
  })

type Watched = { shown?: number; events: PerformanceEventTiming[] }

// Only Chrome can pretend a line. This one has 20 Mbit/s, and an answer takes 40 ms longer.
test.runIf(browserName === 'chromium')('the board with 500 cards is there within two seconds, later within one, and answers at once', { timeout: 60_000 }, async () => {
  const { page: ann } = await server.signIn('ann@example.com', '/w/blue-door')
  const own = await chromium.launch({ ...launchOptions, args: [await trusted()] })
  try {
    const context = await own.newContext({ baseURL: server.address, storageState: await ann.context().storageState(), viewport: { width: 1920, height: 1080 } })
    const page = await context.newPage()
    const line = await context.newCDPSession(page)
    await line.send('Network.enable')
    await line.send('Network.emulateNetworkConditions', { offline: false, latency: 40, downloadThroughput: 2.5e6, uploadThroughput: 2.5e6 })
    await page.addInitScript(() => {
      const at = window as unknown as Watched
      at.events = []
      new PerformanceObserver(list => at.events.push(...(list.getEntries() as PerformanceEventTiming[]))).observe({ type: 'event', durationThreshold: 16 } as PerformanceObserverInit)
      const watch = new MutationObserver(() => {
        if (!document.querySelector('[data-card]')) return
        watch.disconnect()
        requestAnimationFrame(() => setTimeout(() => (at.shown = performance.now())))
      })
      watch.observe(document, { subtree: true, childList: true })
    })
    const open = async () => {
      await page.goto('about:blank')
      await page.goto('/w/blue-door/p/BOARD')
      await page.waitForFunction(() => (window as unknown as Watched).shown)
      return page.evaluate(() => ({
        shown: (window as unknown as Watched).shown!,
        kilobytes: performance.getEntriesByType('resource').reduce((sum, e) => sum + (e as PerformanceResourceTiming).transferSize, 0) / 1000,
      }))
    }
    const first = await open()
    const later = [await open(), await open(), await open()].sort((a, b) => a.shown - b.shown)[0]!
    const slower = process.env.CI ? 4 : 1.25 // on a quiet laptop of 2020 it is there after 960 ms, which is close to the limit
    expect(first.shown).toBeLessThan(2000 * slower)
    expect(later.shown).toBeLessThan(1000 * slower)
    expect(later.kilobytes, 'the scripts are kept, and the answers are packed').toBeLessThan(100)

    await page.locator('[data-card]').nth(400).waitFor()
    await page.locator('[data-card]').first().click()
    await page.waitForURL('**task=BOARD-*')
    await page.keyboard.press('Escape')
    for (let n = 0; n < 20; n++) await page.keyboard.press('ArrowDown', { delay: 30 })
    await page.waitForTimeout(500) // the browser tells of them a moment later
    // A press has several events. The longest counts, until something of it is on the screen.
    const answers = await page.evaluate(() => {
      const some = (window as unknown as Watched).events.filter(e => e.interactionId)
      return [...Map.groupBy(some, e => e.interactionId).values()].map(all => Math.max(...all.map(e => e.duration))).sort((a, b) => a - b)
    })
    expect(answers.length).toBeGreaterThan(5)
    expect(answers[Math.floor(answers.length * 0.95)]).toBeLessThan(200 * slower)
  } finally {
    await own.close()
  }
})

test('20,000 tasks scroll without stops', { timeout: 120_000 }, async () => {
  await server.project('BIG', 20_000)
  const ann = await server.signIn('ann@example.com', '/w/blue-door')
  const { page } = ann
  await page.goto('/w/blue-door/p/BIG?layout=list&columns=key,title,status,priority,assignee,labels,due_date')
  await page.locator('[data-row]').first().waitFor()
  await ann.sees('More than 1,000 tasks')
  // A menu that was opened once does not open by itself when its row comes back.
  await page.locator('[data-row] [data-cell=status]').nth(3).click()
  await page.getByRole('menu').waitFor() // its script comes with the first press
  await ann.press('Escape')
  await expect.poll(() => page.evaluate(() => (document.activeElement as HTMLElement).dataset.cell)).toBe('status') // The row with the focus is always drawn, so the focus has to go to another one.
  await page.locator('[aria-rowindex="7"] [data-cell=title]').focus()
  await page.mouse.move(600, 400)
  await page.mouse.wheel(0, 20_000)
  await expect.poll(() => page.locator('[aria-rowindex="5"]').count()).toBe(0)
  await page.mouse.wheel(0, -20_000)
  await page.locator('[aria-rowindex="5"]').waitFor()
  await page.waitForTimeout(200)
  expect(await page.getByRole('menu').count()).toBe(0)
  await page.evaluate(() => {
    const frames: number[] = ((window as unknown as { frames: number[] }).frames = [])
    const next = (at: number) => frames.push(at) && requestAnimationFrame(next)
    requestAnimationFrame(next)
  })
  for (let i = 0; i < 200; i++) {
    await page.mouse.wheel(0, 400)
    await page.waitForTimeout(10)
  }
  const waits = await page.evaluate(() => (window as unknown as { frames: number[] }).frames.map((at, i, all) => at - (all[i - 1] ?? at)).sort((a, b) => a - b))
  // Firefox goes on scrolling for a moment, and on a busy computer it leaves out some turns of the wheel.
  await expect.poll(async () => (await page.mouse.wheel(0, 4000), Math.max(...(await page.locator('[data-row]').evaluateAll(all => all.map(r => Number(r.ariaRowIndex)))))), patient).toBeGreaterThan(1000)
  const drawn = await page.locator('[data-row]').count()
  expect(waits[Math.floor(waits.length * 0.99)]).toBeLessThan(process.env.CI ? 200 : 50) // milliseconds. One long one can come from another program.
  expect(drawn).toBeLessThan(80)
  expect(ann.faults.filter(f => !/changes|stream|Failed to load/.test(f))).toEqual([])
})
