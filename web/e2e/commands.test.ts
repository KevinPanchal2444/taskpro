import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  await server.project('WEB', 3)
  ann = await server.signIn('ann@example.com', '/w/blue-door')
}, 120_000)
afterAll(() => server.stop())

const newest = () => server.ask(`select p.key || '-' || t.number || ' ' || t.title from tasks t join projects p on p.id = t.project_id order by t.created_at desc limit 1`)
const task = (key: string, what: string) => server.ask(`select ${what} from tasks t join projects p on p.id = t.project_id join statuses s on s.id = t.status_id where p.key || '-' || t.number = '${key}'`)
const has = (selector: string) => expect.poll(() => ann.page.evaluate(s => !!document.activeElement?.closest(s), selector)).toBe(true)
const isClosed = () => expect.poll(() => ann.page.locator('[role=dialog], [role=menu]').count()).toBe(0)

test('a task can be created from every page in less than five seconds', { timeout: 90_000 }, async () => {
  const { page } = ann
  const pages = ['', '/projects', '/p/OPS', '/p/OPS?layout=list', '/p/OPS?task=OPS-1', '/p/WEB/bin', '/p/WEB/settings/general', '/p/WEB/settings/people', '/p/WEB/settings/statuses', '/t/OPS-2', '/settings/people', '/settings/general']
  for (const [at, path] of pages.entries()) {
    await page.goto(`/w/blue-door${path}`)
    await page.locator('main h1, main [data-task]').first().waitFor()
    const from = Date.now()
    await expect.poll(async () => (await page.getByRole('dialog').count()) || (await ann.press('c'), 0), { interval: 300 }).toBe(1)
    await has('[role=dialog] input[name=title]')
    await page.keyboard.type(`Number ${at}`)
    await ann.press('Enter')
    await ann.sees(/\w+-\d+ created/)
    await isClosed()
    expect(Date.now() - from, path).toBeLessThan(5000)
    // In the project that is open, and otherwise in that of the last task.
    const project = /(OPS|WEB)/.exec(path)?.[1] ?? { '': 'OPS', '/projects': 'OPS' }[path] ?? 'OPS'
    expect(await newest(), path).toMatch(new RegExp(`^${project}-\\d+ Number ${at}$`))
  }
  expect(ann.faults).toEqual([])
})

test('a new task with everything, and another one after it', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await ann.button('New task')
  const dialog = page.getByRole('dialog')
  const chip = (field: string) => dialog.locator(`[data-chip=${field}]`)
  const set = async (field: string, typed: string) => {
    await ann.to(chip(field))
    await ann.press('Enter')
    await ann.choose(typed)
    await expect.poll(() => chip(field).evaluate(e => e === document.activeElement)).toBe(true)
  }
  await has('[role=dialog] input[name=title]')
  await page.keyboard.type('Paint the fence')
  await set('project', 'Project WEB')
  await set('status_id', 'In progress')
  await set('assignee_id', 'Bob')
  await set('priority', 'High')
  await set('due_date', 'Tomorrow')
  await ann.to(chip('label_ids'))
  await ann.press('Enter')
  await page.getByRole('menuitemcheckbox', { name: 'Roof' }).click()
  await ann.press('Escape')
  await page.getByRole('menu').waitFor({ state: 'detached' })
  await ann.to(dialog.getByLabel('Description'))
  await page.keyboard.type('With *two* coats')
  await ann.to(dialog.getByLabel('Create another one after this'))
  await ann.press('Space')
  await ann.press('ControlOrMeta+Enter')
  await ann.sees('WEB-')
  const all = `t.title || ', ' || s.name || ', ' || t.priority || ', ' || (t.due_date - current_date between 0 and 2) || ', ' || (select name from auth.users where id = t.assignee_id) || ', ' || (select string_agg(l.name, '') from task_labels tl join labels l on l.id = tl.label_id where tl.task_id = t.id) || ', ' || t.description`
  const key = (await newest()).split(' ')[0]!
  expect(await task(key, all)).toBe('Paint the fence, In progress, 3, true, Bob Ray, Roof, With *two* coats')

  // The next one keeps the project, the labels and the assignee.
  await has('[role=dialog] input[name=title]')
  expect(await dialog.getByLabel('Title').inputValue()).toBe('')
  await page.keyboard.type('Oil the gate')
  await ann.press('Enter')
  await expect.poll(newest).toMatch(/^WEB-\d+ Oil the gate$/)
  expect(await task((await newest()).split(' ')[0]!, `s.name || ', ' || t.priority || ', ' || coalesce(t.due_date::text, 'none') || ', ' || (select name from auth.users where id = t.assignee_id) || ', ' || (select count(*) from task_labels tl where tl.task_id = t.id)`)).toBe('To do, 0, none, Bob Ray, 1')

  // Without a title it is not sent, and what is typed survives closing.
  await ann.press('Enter')
  await ann.sees('Write a title')
  await page.keyboard.type('Half a thought')
  await ann.press('Escape')
  await isClosed()
  await ann.press('c')
  await expect.poll(() => dialog.getByLabel('Title').inputValue()).toBe('Half a thought')
  await ann.press('Escape')
  await isClosed()
  expect(ann.faults).toEqual([])
})

test('search and commands', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().waitFor()
  const search = async (text: string) => {
    await isClosed()
    await ann.press('ControlOrMeta+k')
    await has('[role=dialog] [role=combobox]')
    await page.keyboard.type(text)
  }
  const chosen = () => page.locator('[role=option][aria-selected=true]').innerText().then(t => t.replace(/\s+/g, ' '))
  await search('task 4')
  await expect.poll(chosen).toBe('Task 4 OPS-4 · Project OPS')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/t/OPS-4')

  await search('web-2') // which no page has loaded
  await ann.sees('Press Enter to open this task')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/t/WEB-2')
  await search('WEB-999')
  await ann.press('Enter')
  await ann.sees('There is no task WEB-999, or you may not see it')
  await ann.press('Escape')
  await isClosed()

  await search('bob')
  await expect.poll(chosen).toBe('Bob Ray tasks in Project WEB')
  await ann.press('Enter')
  await page.waitForURL(url => url.pathname.endsWith('/p/WEB') && url.search.includes('assignee'))
  await search('dark')
  await ann.press('Enter')
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.theme)).toBe('dark')
  await isClosed()
  await search('new project')
  await ann.press('Enter')
  await page.getByRole('dialog').getByLabel('Name of the project').waitFor()
  await expect.poll(() => page.getByRole('dialog').count()).toBe(1) // That for searching has gone. The new one hears Esc a step after it is drawn.
  await ann.press('Escape')
  await isClosed()
  await search('')
  await ann.press('ArrowDown')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/p/WEB')
  expect(ann.faults).toEqual([])
})

test('single letters on a card, a row and an open task, and without them', { timeout: 90_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  const card = page.locator('[data-card]').filter({ hasText: 'OPS-3' }).first()
  await card.focus()
  await ann.press('p')
  await ann.choose('Low')
  await expect.poll(() => task('OPS-3', 't.priority::text')).toBe('1')
  await expect.poll(() => card.evaluate(e => e === document.activeElement)).toBe(true)
  await ann.press('a')
  await ann.choose('Ann')
  await expect.poll(() => task('OPS-3', 'coalesce((select name from auth.users where id = t.assignee_id), \'\')')).toBe('Ann Lee')
  await expect.poll(() => card.evaluate(e => e === document.activeElement)).toBe(true)
  await ann.press('d')
  await page.getByRole('menuitemradio', { name: 'Another day' }).click()
  await page.getByRole('dialog').waitFor()
  await ann.press('Escape')
  await isClosed()
  await expect.poll(() => card.evaluate(e => e === document.activeElement)).toBe(true)

  // My work has it now. From row to row, and into the task.
  await page.goto('/w/blue-door')
  await page.locator('[data-task-row]').first().waitFor()
  await ann.press('j')
  await has('[data-task-row]')
  await page.goto('/w/blue-door/p/OPS?task=OPS-3')
  await page.locator('[data-edit-description]').waitFor()
  await ann.press('s')
  await ann.choose('In progress')
  await expect.poll(() => task('OPS-3', 's.name')).toBe('In progress')
  await expect.poll(() => page.locator('span[aria-haspopup=menu]').count()).toBe(0) // until its menu has closed, a letter does nothing
  await ann.press('l')
  await page.getByRole('menuitemcheckbox', { name: 'Water' }).click()
  // Whoever goes on at once keeps the focus: it does not come back from the menu a moment later.
  const stays = page.evaluate(async () => {
    const next = document.querySelector<HTMLElement>('[data-edit-description]')!
    while (document.querySelector('[role=menu]')) await new Promise(requestAnimationFrame)
    next.focus()
    await new Promise(done => setTimeout(done, 300))
    return document.activeElement === next
  })
  await ann.press('Escape')
  expect(await stays).toBe(true)
  await expect.poll(() => page.locator('aside [data-field=label_ids]').innerText()).toContain('Water')
  await ann.press('e')
  await has('[contenteditable=true], textarea')
  await page.keyboard.type('scale') // letters in a text are letters
  expect(await page.locator('[role=dialog], [role=menu]').count()).toBe(0)
  await ann.press('Escape')
  await ann.button('Cancel')

  await ann.press('?')
  await ann.to(page.getByRole('dialog').getByLabel('Single letters do something'))
  await ann.press('Space')
  await ann.press('Escape')
  await isClosed()
  for (const key of ['c', 's', '?', 'e', 'j']) await ann.press(key)
  await page.waitForTimeout(500)
  expect(await page.locator('[role=dialog], [role=menu], [contenteditable=true]').count()).toBe(0)
  await page.goto('/account/profile')
  const box = page.getByLabel('Single letters do something')
  expect(await box.isChecked()).toBe(false)
  await box.check()
  await page.goto('/w/blue-door')
  await page.locator('[data-task-row]').first().waitFor()
  await ann.press('c')
  await page.getByRole('dialog').waitFor()
  expect(ann.faults).toEqual([])
})
