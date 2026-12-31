import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

// One working day with the keyboard alone. The set-up, inviting and a project with people, the main paths before these, are
// walked in people.test.ts and projects.test.ts. Each ends by comparing the page with the database.
let server: Filled
let ann: Somebody
let bob: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 0)
  ;[ann, bob] = await Promise.all([server.signIn('ann@example.com', '/w/blue-door/p/OPS'), server.signIn('bob@example.com', '/w/blue-door/inbox')])
  // A press of the mouse anywhere would make this another test. Enter and the space bar also click, but press no button.
  await ann.page.evaluate(() => addEventListener('pointerdown', () => (document.documentElement.dataset.mouse = ''), true))
  ann.page.on('filechooser', () => {}) // from now on, or the browser may open a window of its own
}, 120_000)
afterAll(() => server?.stop(), 60_000)

const flat = (sql: string) => sql.replace(/\s+/g, ' ')
const board = flat(`select string_agg(line, ' | ' order by position) from (
  select s.position, s.name || ': ' || coalesce(string_agg(t.title, ', ' order by t.rank collate "C", t.id), '') as line
  from projects p join statuses s on s.project_id = p.id left join tasks t on t.status_id = s.id and t.deleted_at is null where p.key = 'OPS' group by s.id) lines`)
const seen = () =>
  ann.page.locator('[data-column]').evaluateAll(all => all.map(c => `${c.ariaLabel}: ${[...c.querySelectorAll('[data-card] > button:first-child')].map(b => b.textContent).join(', ')}`).join(' | '))
const card = (title: string) => ann.page.locator('[data-card]', { has: ann.page.getByRole('button', { name: title, exact: true }) })
const isBoth = async (expected: string) => {
  await expect.poll(seen, { timeout: 5_000 }).toBe(expected)
  await expect.poll(() => server.ask(board), { timeout: 5_000 }).toBe(expected)
}
const choose = async (button: string, file: { name: string; mimeType: string; buffer: Buffer }) => {
  const [chooser] = await Promise.all([ann.page.waitForEvent('filechooser'), ann.button(button)])
  await chooser.setFiles(file)
}

test('five tasks are written and moved', { timeout: 60_000 }, async () => {
  await ann.button('New task in To do')
  for (const title of ['Order oil', 'Check the lamps', 'Paint the door', 'Count the ropes', 'Clean the pump']) {
    await ann.page.keyboard.type(title)
    await ann.press('Enter')
  }
  await ann.press('Escape')
  await isBoth('To do: Order oil, Check the lamps, Paint the door, Count the ropes, Clean the pump | In progress:  | Done: ')

  await ann.to(card('Order oil'))
  await ann.press('Control+Shift+ArrowRight')
  await isBoth('To do: Check the lamps, Paint the door, Count the ropes, Clean the pump | In progress: Order oil | Done: ')
  await ann.press('ArrowLeft')
  await ann.press('Control+Shift+ArrowDown')
  await isBoth('To do: Paint the door, Check the lamps, Count the ropes, Clean the pump | In progress: Order oil | Done: ')
})

test('the tasks are filtered, and the filter is saved as a view', { timeout: 60_000 }, async () => {
  await ann.button('Filter')
  await ann.choose('Status')
  await ann.to(ann.page.getByRole('dialog').getByRole('checkbox', { name: 'In progress', exact: true }))
  await ann.press('Space')
  await ann.press('Escape')
  await expect.poll(() => ann.page.locator('[data-card]').count()).toBe(1)
  await ann.button('Save as view')
  await ann.page.getByRole('dialog').waitFor()
  await ann.page.keyboard.type('On the bench')
  await ann.press('Enter')
  await ann.sees('View "On the bench" saved')
  await expect.poll(() => ann.page.locator('main h1').innerText()).toBe('On the bench')
  // The title is there a moment before the tasks.
  await expect.poll(() => ann.page.locator('[data-condition]').allInnerTexts()).toEqual(['Status: In progress'])
  await expect.poll(() => ann.page.locator('[data-card]').count()).toBe(1)
  const saved = `select concat_ws(' ', v.name, v.layout, v.shared, (select s.name from statuses s where position(s.id::text in v.query::text) > 0)) from views v`
  expect(await server.ask(saved)).toBe('On the bench board f In progress')
})

test('a comment mentions somebody, who finds it in the inbox and in a mail', { timeout: 90_000 }, async () => {
  await ann.to(card('Order oil'))
  await ann.press('Enter')
  await ann.button('Write a comment')
  const field = ann.page.getByRole('textbox', { name: 'Comment', exact: true })
  await expect.poll(() => field.getAttribute('contenteditable')).toBe('true')
  await ann.page.keyboard.type('Ask @Bo')
  await ann.page.getByRole('option', { name: 'Bob Ray' }).waitFor()
  await ann.press('Enter')
  await ann.page.keyboard.type('for the key')
  await ann.to(ann.page.getByRole('button', { name: 'Comment', exact: true }))
  await ann.press('Enter')
  await ann.page.locator('[data-comment]').getByText('@Bob Ray').waitFor()

  await bob.sees('Ann Lee mentioned you')
  await bob.sees('Order oil')
  const news = `select string_agg(u.name || ' ' || n.kind || ' ' || t.title || ' ' || (n.read_at is null), ', ') from notifications n join auth.users u on u.id = n.user_id join tasks t on t.id = n.task_id`
  expect(await server.ask(news)).toBe('Bob Ray mentioned Order oil true')

  // A mail comes when he has not read it for ten minutes. The time passes in the database, and the job begins at once.
  await server.put(`update notifications set created_at = created_at - interval '11 minutes'`)
  await server.put(`insert into river.river_job (kind, args, max_attempts, state, queue) values ('mail_unread', '{}', 1, 'available', 'default')`)
  const { text } = await server.mail()
  expect(text).toContain('bob@example.com')
  expect(text).toMatch(/Ann Lee mentioned you in OPS-1 Order oil/)

  await bob.to(bob.page.locator('[data-open="OPS-1"]'))
  await bob.press('Enter')
  await bob.page.locator('[data-comment]').getByText('for the key').waitFor()
  await expect.poll(() => server.ask(news)).toBe('Bob Ray mentioned Order oil false')
})

test('a picture is attached, and is there for the other one too', { timeout: 60_000 }, async () => {
  const picture = await ann.page.evaluate(async () => {
    const canvas = Object.assign(document.createElement('canvas'), { width: 40, height: 30 })
    canvas.getContext('2d')!.fillRect(0, 0, 40, 30)
    return [...new Uint8Array(await (await new Promise<Blob | null>(done => canvas.toBlob(done)))!.arrayBuffer())]
  })
  await choose('Add files', { name: 'pump.png', mimeType: 'image/png', buffer: Buffer.from(picture) })
  for (const { page } of [ann, bob])
    await expect.poll(() => page.locator('[data-file] img').first().evaluate(i => (i as HTMLImageElement).naturalWidth), { timeout: 20_000 }).toBeGreaterThan(0)
  expect(await server.ask(`select string_agg(concat_ws(' ', f.name, f.content_type, f.size_bytes, t.title), ', ') from files f join tasks t on t.id = f.task_id`)).toBe(
    `pump.png image/png ${picture.length} Order oil`,
  )
})

test('a table is imported', { timeout: 90_000 }, async () => {
  await ann.press('Escape')
  await ann.to(ann.page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Settings', exact: true }))
  await ann.press('Enter')
  await ann.link('Import')
  await choose('Choose a file', { name: 'Harbour.csv', mimeType: 'text/csv', buffer: Buffer.from('Title;Status\r\nMend the net;To do\r\nSound the horn;Done\r\n') })
  await ann.arrives('**/settings/import/*')
  await ann.sees('Mend the net')
  await ann.button('Check first')
  await ann.sees('2 new tasks')
  await ann.button('Import 2 tasks')
  await ann.page.locator('[data-import=finished]').waitFor()
  await ann.link('Open Harbour')
  await ann.sees('Mend the net')
  await ann.sees('Sound the horn')
  expect(await server.ask(`select string_agg(t.title || ' ' || s.category, ', ' order by t.number) from tasks t join statuses s on s.id = t.status_id join projects p on p.id = t.project_id where p.name = 'Harbour'`)).toBe(
    'Mend the net todo, Sound the horn done',
  )
  expect(await ann.page.evaluate(() => document.documentElement.dataset.mouse)).toBeUndefined()
  expect([...ann.faults, ...bob.faults]).toEqual([])
})
