import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody

/** Gives Ann these tasks of a project: the number, and the day on which it is due. */
const give = (key: string, due: Record<number, string | null>) =>
  Promise.all(
    Object.entries(due).map(([number, day]) =>
      server.put(
        `update tasks t set assignee_id = (select id from auth.users where name = 'Ann Lee'), due_date = ${day ? `date '${day}'` : 'null'} from projects p where p.id = t.project_id and p.key = '${key}' and t.number = ${number}`,
      ),
    ),
  )
const row = ({ page }: Somebody, key: string) => page.locator(`[data-task-row="${key}"]`)
/** What stands in the margin, with the tasks beside it. */
const groups = ({ page }: Pick<Somebody, 'page'>) =>
  page.locator('main section').evaluateAll(all =>
    all.map(part => {
      const heading = part.querySelector('h2')!
      const rows = [...part.querySelectorAll<HTMLElement>('[data-task-row]')].map(r => r.dataset.taskRow)
      const { day, today } = heading.querySelector<HTMLElement>('[data-day]')?.dataset ?? {}
      return `${today ? 'today ' : ''}${day ?? heading.textContent}: ${rows.join(' ')}`
    }),
  )
const inDatabase = (key: string) =>
  server.ask(
    `select s.name || ' ' || t.rank || ' ' || (t.completed_at is not null) from tasks t join projects p on p.id = t.project_id join statuses s on s.id = t.status_id where p.key || '-' || t.number = '${key}'`,
  )

beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  await server.project('WEB', 3)
  ann = await server.signIn('ann@example.com', '/w/blue-door/projects')
}, 120_000)
afterAll(() => server.stop(), 60_000)

test('whoever has nothing to do is shown the way to the projects', async () => {
  await ann.link('My work')
  await ann.sees('Nothing is assigned to you.')
  await ann.link('Look at the projects')
  await ann.arrives('**/w/blue-door/projects')
})

test('at midnight the groups change, in three time zones', { timeout: 60_000 }, async () => {
  // A Thursday. In Cairo the clocks go forward in the night after it, so that the next day has no midnight.
  await give('OPS', { 1: '2031-04-23', 2: '2031-04-24', 3: '2031-04-24', 4: '2031-04-25', 6: '2031-05-01', 7: '2031-05-02', 9: null }) // The second one is done.
  await give('WEB', { 1: '2031-04-24' })
  const state = await ann.page.context().storageState()
  await Promise.all(
    Object.entries({ 'Pacific/Kiritimati': '+14:00', 'Africa/Cairo': '+02:00', 'America/Los_Angeles': '-07:00' }).map(async ([timezoneId, offset]) => {
      const context = await server.browser.newContext({ baseURL: server.address, ignoreHTTPSErrors: true, storageState: state, timezoneId })
      const page = await context.newPage()
      await page.clock.install({ time: `2031-04-24T23:59:00${offset}` })
      await page.goto('/w/blue-door')
      await page.locator('[data-task-row]').first().waitFor()
      expect(await groups({ page }), timezoneId).toEqual([
        'Overdue: OPS-1',
        'today 2031-04-24: OPS-3 WEB-1', // the most urgent first
        '2031-04-25: OPS-4',
        '2031-05-01: OPS-6',
        'Later: OPS-7',
        'No date: OPS-9',
      ])
      await page.clock.runFor(70_000)
      await expect
        .poll(() => groups({ page }), { message: timezoneId })
        .toEqual(['Overdue: OPS-1 OPS-3 WEB-1', 'today 2031-04-25: OPS-4', '2031-05-01: OPS-6', '2031-05-02: OPS-7', 'No date: OPS-9'])
      await context.close()
    }),
  )
})

test('finished with a press, and with "Undo" back to the old status and the old place', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door')
  const box = row(ann, 'OPS-3').getByRole('checkbox')
  await box.waitFor()
  const [before, shown] = [await inDatabase('OPS-3'), await groups(ann)]
  await ann.to(box)
  await ann.press('Space')
  await ann.sees('Status of OPS-3: Done')
  expect(await inDatabase('OPS-3')).toMatch(/^Done .* true$/)
  expect(await box.getAttribute('aria-checked')).toBe('true')
  expect(await groups(ann)).toEqual(shown) // It stays where it was, so that nothing jumps.
  await ann.button('Undo')
  await expect.poll(() => box.getAttribute('aria-checked')).toBe('false')
  await expect.poll(() => inDatabase('OPS-3')).toBe(before)
  expect(await groups(ann)).toEqual(shown)

  // Without it the row goes after ten seconds, and the focus to the next one.
  await ann.to(box)
  await ann.press('Enter')
  await expect.poll(() => inDatabase('OPS-3')).toMatch(/^Done/)
  await page.waitForTimeout(5000)
  expect(await row(ann, 'OPS-3').count()).toBe(1)
  await expect.poll(() => row(ann, 'OPS-3').count(), { timeout: 10_000 }).toBe(0)
  await expect.poll(() => page.evaluate(() => document.activeElement?.closest<HTMLElement>('[data-task-row]')?.dataset.taskRow)).toBe('WEB-1')
})

test('the box opens the other statuses with Shift and Enter, a right click and a long press', { timeout: 60_000 }, async () => {
  const { page } = ann
  const box = row(ann, 'OPS-4').getByRole('checkbox')
  const statusIs = (name: string) => expect.poll(() => inDatabase('OPS-4')).toMatch(new RegExp(`^${name}`))
  await ann.to(box)
  await ann.press('Shift+Enter')
  await ann.choose('To do')
  await statusIs('To do')
  await expect.poll(() => box.evaluate(e => e === document.activeElement)).toBe(true)

  await box.click({ button: 'right' })
  await page.getByRole('menuitemradio', { name: 'In progress' }).click()
  await statusIs('In progress')

  const again = page.locator('[data-task-row="OPS-4"] [role=checkbox]') // Beside an open menu nothing has a role.
  await box.dispatchEvent('pointerdown', { pointerType: 'touch', bubbles: true })
  await page.getByRole('menuitemradio', { name: 'To do' }).waitFor()
  await again.dispatchEvent('pointerup', { pointerType: 'touch', bubbles: true })
  await again.dispatchEvent('click') // which some phones send afterwards
  await page.getByRole('menuitemradio', { name: 'To do' }).click()
  await statusIs('To do')
})

test('another day moves the row, and the focus goes with it', { timeout: 60_000 }, async () => {
  const { page } = ann
  const day = row(ann, 'OPS-9').getByRole('button', { name: 'Due date' })
  await ann.to(day)
  await ann.press('Enter')
  await ann.choose('Today')
  await expect.poll(async () => (await groups(ann)).find(g => g.startsWith('today'))).toMatch(/: OPS-9$/)
  await expect.poll(() => day.evaluate(e => e === document.activeElement)).toBe(true)

  // What somebody else gives her comes by itself, and what they take away goes.
  const bob = await server.signIn('bob@example.com', '/w/blue-door/t/WEB-3')
  const field = bob.page.locator('[data-field=assignee_id]').first()
  for (const [name, count] of [['Ann', 1], ['Nobody', 0]] as const) {
    await bob.to(field)
    await bob.press('Enter')
    await bob.choose(name)
    await expect.poll(() => row(ann, 'WEB-3').count(), { timeout: 10_000 }).toBe(count)
  }

  await ann.to(page.getByRole('link', { name: 'Task 9', exact: true }))
  await ann.press('Enter')
  await page.locator('aside').getByRole('heading', { name: 'Task 9' }).waitFor()
  await ann.button('Close')
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('Task 9')
  expect([...ann.faults, ...bob.faults]).toEqual([])
})

test('the bin: by day, and back again', { timeout: 60_000 }, async () => {
  const { page } = ann
  const bin = () => page.locator('main section').evaluateAll(all => all.map(part => `${part.querySelector('header')!.innerText}: ${[...part.querySelectorAll('li')].map(li => li.innerText.replace(/\s+/g, ' ')).join(', ')}`))
  await page.goto('/w/blue-door/p/OPS')
  await ann.link('Bin')
  await ann.sees('The bin is empty. Deleted tasks stay here for 30 days.')

  await server.put(
    `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, deleted_at, deleted_by)
      select t.workspace_id, t.project_id, n, t.type_id, t.status_id, 'Old ' || n, 'z' || n, t.created_by, now() - interval '1 day', (select id from auth.users where name = 'Bob Ray')
      from tasks t join projects p on p.id = t.project_id, generate_series(18, 19) n where p.key = 'OPS' and t.number = 1`,
  )
  // This one is deleted by Bob on the screen, and comes by itself.
  const bob = await server.signIn('bob@example.com', '/w/blue-door/t/OPS-10')
  await bob.page.getByRole('button', { name: /^More/ }).first().click()
  await bob.page.getByRole('menuitem', { name: 'Delete task' }).click()
  await bob.sees(/OPS-10 is in the bin/)
  await expect.poll(async () => (await bin())[0], { timeout: 10_000 }).toBe('Today: Task 10 OPS-10 · Bob Ray Restore')
  expect((await bin())[1]).toMatch(/^Yesterday: .*OPS-1[89] · Bob Ray Restore, .*OPS-1[89] · Bob Ray Restore$/)

  await ann.button('Restore OPS-18')
  await ann.sees('OPS-18 is back')
  await expect.poll(async () => (await bin())[1]).toBe('Yesterday: Old 19 OPS-19 · Bob Ray Restore')
  expect(await server.ask(`select count(*)::text from tasks t join projects p on p.id = t.project_id where p.key = 'OPS' and t.number = 18 and t.deleted_at is null`)).toBe('1')
  await expect.poll(() => page.evaluate(() => document.activeElement !== document.body)).toBe(true)
  expect([...ann.faults, ...bob.faults]).toEqual([])
})
