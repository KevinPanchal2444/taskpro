import { afterAll, beforeAll, expect, test } from 'vitest'
import { browserName } from './browser'
import { patient } from './look'
import { filled, type Filled } from './filled'

// What watches the clock runs alone, after all other tests: beside them it would measure how busy the computer is.
let server: Filled
beforeAll(async () => void (server = await filled()), 60_000)
afterAll(() => server?.stop())

test('500 cards are drawn within half a second, and one of them follows the hand', { timeout: 60_000 }, async () => {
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
