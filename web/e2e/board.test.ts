import { afterAll, beforeAll, expect, test } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start()), 300_000)
afterAll(() => server?.stop(), 60_000)

const password = 'seven quiet harbours'
const flat = (sql: string) => sql.replace(/\s+/g, ' ')
const count = (change: string) => flat(`with changed as (${change} returning 1) select count(*)::text from changed`)
/** The titles in each column, in their order, as the database has them. */
const board = flat(`select string_agg(line, ' | ' order by position) from (
  select s.position, s.name || ': ' || coalesce(string_agg(t.title, ' ' order by t.rank collate "C", t.id), '') as line
  from projects p join statuses s on s.project_id = p.id left join tasks t on t.status_id = s.id and t.deleted_at is null where p.key = 'OPS' group by s.id) lines`)

type Somebody = Awaited<ReturnType<typeof person>>
/** The same as somebody sees it. */
const seen = ({ page }: Somebody) =>
  page.locator('[data-column]').evaluateAll(all => all.map(c => `${c.ariaLabel}: ${[...c.querySelectorAll('[data-card] > button:first-child')].map(b => b.textContent).join(' ')}`).join(' | '))
const isEverywhere = async (expected: string, ...people: Somebody[]) => {
  for (const somebody of people) await expect.poll(() => seen(somebody), { timeout: 3_000 }).toBe(expected)
  await expect.poll(() => server.ask(board), { timeout: 3_000 }).toBe(expected)
}
/** What a screen reader said last. */
const hears = ({ page }: Somebody, text: string) => expect.poll(() => page.locator('[aria-live]').allTextContents().then(all => all.join(' ')), { timeout: 3_000 }).toContain(text)

async function signIn(email: string) {
  const somebody = await person(server.browser, server.address)
  await somebody.page.setViewportSize({ width: 1280, height: 720 })
  await somebody.page.goto('/sign-in?to=/w/blue-door/p/OPS')
  await somebody.page.getByLabel('Mail address').fill(email)
  await somebody.page.getByLabel('Password', { exact: true }).fill(password)
  await somebody.page.keyboard.press('Enter')
  await somebody.page.locator('[data-column]').first().waitFor()
  return somebody
}
const card = ({ page }: Somebody, title: string) => page.locator('[data-card]', { has: page.getByRole('button', { name: title, exact: true }) })

let ann: Somebody
let bob: Somebody
test('a board fills by typing, and somebody else sees it', { timeout: 60_000 }, async () => {
  ann = await person(server.browser, server.address)
  await ann.page.goto(`/setup#${server.setup}`)
  await ann.field('Your name', 'Ann Lee')
  await ann.field('Mail address', 'ann@example.com')
  await ann.field('Password', password)
  await ann.press('Enter')
  await ann.field('Name of the workspace', 'Blue Door')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door')
  await server.ask(count(`insert into auth.users (name, email, password_hash) select 'Bob Ray', 'bob@example.com', password_hash from auth.users`))
  await server.ask(count(`insert into workspace_members (workspace_id, user_id, role) select w.id, u.id, 'member' from workspaces w, auth.users u where u.name = 'Bob Ray'`))
  await ann.link('Projects')
  await ann.button('Create project')
  await ann.field('Name of the project', 'Operations')
  await ann.field('Key', 'OPS')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/p/OPS')
  bob = await signIn('bob@example.com')

  await ann.page.setViewportSize({ width: 1280, height: 720 })
  await ann.button('New task in To do')
  for (const title of ['a', 'b', 'c', 'd']) {
    await ann.page.keyboard.type(title)
    await ann.press('Enter')
  }
  await ann.press('Escape')
  await isEverywhere('To do: a b c d | In progress:  | Done: ', ann, bob)
  await hears(ann, 'OPS-4 created')
})

test('dragging, the dialog and the keys lead to the same, and a screen reader hears the place', { timeout: 90_000 }, async () => {
  // With the mouse: "b" above "d", then into another column.
  const drag = async (title: string, to: { x: number; y: number }) => {
    const from = (await card(ann, title).boundingBox())!
    await ann.page.mouse.move(from.x + 40, from.y + 20)
    await ann.page.mouse.down()
    await ann.page.mouse.move(from.x + 60, from.y + 30, { steps: 3 })
    await ann.page.mouse.move(to.x, to.y, { steps: 8 })
    await ann.page.mouse.up()
  }
  const top = async (title: string) => {
    const { x, y } = (await card(ann, title).boundingBox())!
    return { x: x + 40, y: y + 5 }
  }
  await drag('b', await top('d'))
  await isEverywhere('To do: a c b d | In progress:  | Done: ', ann, bob)
  await hears(ann, 'OPS-2 moved to To do, position 3 of 4')
  const column = (await ann.page.getByRole('region', { name: 'In progress' }).boundingBox())!
  await drag('c', { x: column.x + 60, y: column.y + 200 })
  await isEverywhere('To do: a b d | In progress: c | Done: ', ann, bob)
  await hears(ann, 'OPS-3 moved to In progress, position 1 of 1')

  // Esc puts it back, and the press at the end opens nothing.
  await ann.page.mouse.move((await top('a')).x, (await top('a')).y)
  await ann.page.mouse.down()
  await ann.page.mouse.move(column.x + 60, column.y + 200, { steps: 8 })
  await ann.press('Escape')
  await ann.page.mouse.up()
  await isEverywhere('To do: a b d | In progress: c | Done: ', ann, bob)
  expect(new URL(ann.page.url()).search).toBe('')

  // With the keys. The focus stays on the card.
  await card(ann, 'a').focus()
  await ann.press('Control+Shift+ArrowDown')
  await isEverywhere('To do: b a d | In progress: c | Done: ', ann, bob)
  await ann.press('Control+Shift+ArrowRight')
  await isEverywhere('To do: b d | In progress: c a | Done: ', ann, bob)
  await ann.press('Control+Shift+ArrowUp')
  await isEverywhere('To do: b d | In progress: a c | Done: ', ann, bob)
  await ann.press('Control+Shift+ArrowRight')
  await isEverywhere('To do: b d | In progress: c | Done: a', ann, bob)
  await hears(ann, 'OPS-1 moved to Done, position 1 of 1')
  await expect.poll(() => card(ann, 'a').evaluate(e => e === document.activeElement)).toBe(true)
  await ann.press('ArrowLeft')
  await expect.poll(() => card(ann, 'c').evaluate(e => e === document.activeElement)).toBe(true)

  // With the dialog, from the keyboard and with the button on the card.
  await ann.press('m')
  await ann.page.getByLabel('Status', { exact: true }).selectOption('To do')
  await ann.page.getByLabel('Place', { exact: true }).selectOption({ label: 'After OPS-2, b' })
  await ann.button('Move task')
  await isEverywhere('To do: b c d | In progress:  | Done: a', ann, bob)
  await expect.poll(() => card(ann, 'c').evaluate(e => e === document.activeElement)).toBe(true)
  await card(ann, 'a').hover()
  await ann.page.getByRole('button', { name: 'Move OPS-1 to another place' }).click()
  await ann.page.getByLabel('Status', { exact: true }).selectOption('To do')
  await ann.page.getByLabel('Place', { exact: true }).selectOption('At the top')
  await ann.button('Move task')
  await isEverywhere('To do: a b c d | In progress:  | Done: ', ann, bob)
  await ann.button('Undo')
  await isEverywhere('To do: b c d | In progress:  | Done: a', ann, bob)

  // Many keys at once: every step waits for the one before.
  await card(ann, 'b').focus()
  for (let i = 0; i < 4; i++) await ann.press(i % 2 ? 'Control+Shift+ArrowLeft' : 'Control+Shift+ArrowRight')
  await ann.press('Control+Shift+ArrowRight')
  await isEverywhere('To do: c d | In progress: b | Done: a', ann, bob)
})

test('a refused move goes back and says why', { timeout: 60_000 }, async () => {
  await ann.page.route('**/move', route =>
    route.fulfill({ status: 403, headers: { 'Taskpro-Request-Id': 'r1', 'Content-Type': 'application/problem+json' }, body: '{"code":"forbidden"}' }),
  )
  await card(ann, 'c').focus()
  await ann.press('Control+Shift+ArrowRight')
  await ann.sees('OPS-3 was not moved. Your role does not allow this.')
  await isEverywhere('To do: c d | In progress: b | Done: a', ann, bob)
  await ann.page.unroute('**/move')

  // Whoever may only read cannot move anything.
  await server.ask(count(`update projects set default_role = 'viewer'`))
  await bob.page.reload()
  await bob.page.locator('[data-column]').first().waitFor()
  await card(bob, 'c').focus()
  await bob.press('Control+Shift+ArrowRight')
  await bob.press('m')
  expect(await bob.page.getByRole('button', { name: /^(New task|Move )/ }).count()).toBe(0)
  await isEverywhere('To do: c d | In progress: b | Done: a', ann, bob)
})

test('one column at a time on a phone, and finished tasks leave after 14 days', { timeout: 60_000 }, async () => {
  await ann.page.setViewportSize({ width: 320, height: 640 })
  await expect.poll(() => seen(ann)).toBe('To do: c d')
  await ann.to(card(ann, 'c'))
  await ann.press('Control+Shift+ArrowRight')
  await expect.poll(() => seen(ann)).toBe('In progress: b c')
  await ann.button('Done 1')
  await expect.poll(() => seen(ann)).toBe('Done: a')

  // The time of a task is set by the database alone, so it is moved there.
  await server.ask(`select set_config('session_replication_role', 'replica', false)`)
  await server.ask(count(`update tasks set completed_at = now() - interval '20 days' where title = 'a'`))
  await server.ask(`select set_config('session_replication_role', 'origin', false)`)
  await ann.page.reload()
  await ann.button('Done 0')
  await ann.sees('Finished in the last 14 days.')
  await expect.poll(() => seen(ann)).toBe('Done: ')
  await ann.link('Show all')
  await expect.poll(() => seen(ann)).toBe('Done: a')
  expect([ann.faults, bob.faults]).toEqual([[], []])
})

test('500 cards are drawn within half a second, and one of them follows the hand', { timeout: 60_000 }, async () => {
  const inWorkspace = `from workspaces w, projects p where p.workspace_id = w.id and p.key = 'BIG'`
  await server.ask(count(`insert into projects (workspace_id, key, name, visibility, created_by) select id, 'BIG', 'Big', 'workspace', (select id from auth.users where name = 'Ann Lee') from workspaces`))
  await server.ask(count(`insert into statuses (workspace_id, project_id, name, category, color, position) select w.id, p.id, 'Step ' || n, 'todo', 'blue', n + 10 ${inWorkspace.replace('from', 'from generate_series(1, 10) n,')}`))
  await server.ask(count(`insert into labels (workspace_id, name, color) select id, 'Label ' || n, 'green' from workspaces, generate_series(1, 5) n`))
  await server.ask(
    count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, assignee_id, due_date, rank, created_by)
      select w.id, p.id, row_number() over (), (select id from task_types t where t.workspace_id = w.id and is_default), s.id, 'Check the valves of pump ' || n || ' before the winter, and write down what is worn',
        n % 5, case when n % 3 > 0 then (select id from auth.users where name = 'Bob Ray') end, date '2026-01-01' + n * 20, 'm' || lpad(n::text, 4, '0'), (select id from auth.users where name = 'Ann Lee')
      ${inWorkspace.replace('from', 'from statuses s, generate_series(1, 50) n,')} and s.project_id = p.id and s.name like 'Step %'`),
  )
  await server.ask(count(`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.workspace_id, t.project_id, t.id, l.id from tasks t, labels l, projects p where p.id = t.project_id and p.key = 'BIG' and right(l.name, 1)::int <= t.number % 4`))

  const { page } = ann
  await page.setViewportSize({ width: 1920, height: 1080 })
  await page.goto('/w/blue-door/projects')
  // In the page itself, because what asks from outside comes later. From the answer of the server until they are on the screen.
  const link = page.getByRole('main').getByRole('link', { name: 'Big' })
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
  await ann.press('Escape')
  await page.mouse.up()
  // The machines of GitHub are shared, and nobody looks at them.
  const slower = process.env.CI ? 4 : 1
  expect(drawn).toBeLessThan(500 * slower)
  expect(waits[Math.floor(waits.length * 0.95)]).toBeLessThan(34 * slower) // two frames of a usual screen
})
