import { afterAll, afterEach, beforeAll, beforeEach, expect, test } from 'vitest'
import type { ProfileBody, ProjectBody, ProjectItem, TaskBody, TaskPageBody } from '../src/api/gen/types'
import { filled, type Filled, type Somebody } from './filled'
import { patient } from './look'

// What fresh eyes found in phase 2: slow and lost answers, two people at the same moment, and unusual texts and keyboards.
let server: Filled
let ann: Somebody
let bob: Somebody
let w: string
let project: ProjectBody

async function api<A>(who: Somebody, method: string, path: string, data?: object): Promise<A> {
  const answer = await who.page.context().request.fetch(`${server.address}/api/v1${path}`, { method, data })
  if (!answer.ok()) throw new Error(`${method} ${path}: ${answer.status()} ${await answer.text()}`)
  return (await answer.json().catch(() => undefined)) as A
}
const byNumber = async (n: number) => {
  const { items } = await api<TaskPageBody>(bob, 'POST', `${w}/tasks/query`, { filter: [{ field: 'project', op: 'in', values: [project.id] }], limit: 200 })
  return items.find(t => t.number === n)!
}
const edit = async (n: number, changes: object) => {
  const t = await byNumber(n)
  return api<TaskBody>(bob, 'PATCH', `${w}/tasks/${t.id}`, { base_version: t.version, changes })
}

beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 30)
  ;[ann, bob] = await Promise.all([server.signIn('ann@example.com', '/w/blue-door'), server.signIn('bob@example.com', '/w/blue-door')])
  const me = await api<ProfileBody>(bob, 'GET', '/me')
  w = `/workspaces/${me.workspaces[0]!.id}`
  const { items } = await api<{ items: ProjectItem[] }>(bob, 'GET', `${w}/projects`)
  project = await api<ProjectBody>(bob, 'GET', `${w}/projects/${items[0]!.id}`)
}, 200_000)
afterAll(() => server?.stop())
beforeEach(async () => {
  const context = ann.page.context()
  const page = await context.newPage()
  await page.setViewportSize({ width: 1280, height: 720 })
  await ann.page.close()
  ann = { ...ann, page, press: key => page.keyboard.press(key) }
})
afterEach(() => ann.page.unrouteAll({ behavior: 'ignoreErrors' }))

const editor = async (name: string) => {
  const field = ann.page.getByRole('textbox', { name, exact: true })
  await expect.poll(() => field.getAttribute('contenteditable')).toBe('true')
  await ann.page.waitForTimeout(200)
  return field
}

const describe = async (n: number, description: string) => {
  const t = await byNumber(n)
  await api(bob, 'PATCH', `${w}/tasks/${t.id}`, { base_version: t.version, changes: { description } })
  return t
}

test('a key that does not exist takes no workspace away', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().waitFor()
  await page.keyboard.press('ControlOrMeta+k')
  await page.getByRole('combobox').fill('OPS-999')
  await page.keyboard.press('Enter')
  await page.getByText('There is no task OPS-999').waitFor()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: /Blue Door/ }).first().click()
  await page.getByRole('link', { name: 'New workspace' }).last().waitFor()
  expect(await page.getByRole('link', { name: 'Blue Door' }).count()).toBeGreaterThan(0)
})

test('a status that the page does not know yet breaks no open task', { timeout: 60_000 }, async () => {
  const { page } = ann
  const parent = await byNumber(1)
  const sub = await api<TaskBody>(bob, 'POST', `${w}/tasks`, { project_id: project.id, parent_id: parent.id, title: 'Buy oil' })
  await page.goto('/w/blue-door/t/OPS-1')
  await page.getByRole('link', { name: 'Buy oil' }).waitFor()
  await page.getByRole('button', { name: 'Write a comment' }).click()
  await editor('Comment')
  await page.keyboard.type('Half a')
  // Only the answer about the project is slow.
  await page.route(`**/projects/${project.id}`, async r => { await new Promise(d => setTimeout(d, 4000)); await r.continue().catch(() => {}) })
  const s = await api<{ id: string }>(ann, 'POST', `${w}/projects/${project.id}/statuses`, { name: 'Waiting', category: 'in_progress', color: 'blue' })
  const now = await api<TaskBody>(bob, 'GET', `${w}/tasks/${sub.id}`)
  await api(bob, 'PATCH', `${w}/tasks/${sub.id}`, { base_version: now.version, changes: { status_id: s.id } })
  await page.waitForTimeout(2500)
  const during = await page.locator('main').innerText()
  await page.waitForTimeout(4000)
  expect(during).toContain('Buy oil')
})

test('a status is deleted while a task and its parent are open', { timeout: 60_000 }, async () => {
  const { page } = ann
  const s = await api<{ id: string }>(ann, 'POST', `${w}/projects/${project.id}/statuses`, { name: 'On hold', category: 'in_progress', color: 'blue' })
  const parent = await byNumber(20)
  const sub = await api<{ id: string; key: string }>(bob, 'POST', `${w}/tasks`, { project_id: project.id, parent_id: parent.id, title: 'Buy oil', status_id: s.id })
  const other = await bob.page.context().newPage()
  await page.goto(`/w/blue-door/t/${parent.key}`)
  await other.goto(`/w/blue-door/t/${sub.key}`)
  await other.locator('[data-field=status_id]').getByText('On hold').waitFor()
  await page.getByRole('link', { name: 'Buy oil' }).waitFor()
  await page.waitForTimeout(1500)
  await api(ann, 'DELETE', `${w}/statuses/${s.id}?move_to=${project.statuses[0]!.id}`)
  await expect.poll(() => other.locator('[data-field=status_id]').innerText(), { timeout: 20_000 }).toContain('To do')
  await page.waitForTimeout(2000)
  expect(await page.getByText('This page could not be shown').count()).toBe(0)
  await page.getByRole('link', { name: 'Buy oil' }).waitFor()
  await other.close()
})

test('a comment whose answer was lost is there once, and what was changed since can be sent as another one', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-2')
  await page.getByRole('button', { name: 'Write a comment' }).click()
  await editor('Comment')
  await page.keyboard.type('One')
  await page.route('**/comments', async r => {
    if (r.request().method() !== 'POST') return r.continue()
    await r.fetch()
    await r.abort()
  })
  await page.keyboard.press('ControlOrMeta+Enter')
  await page.getByText('nobody knows whether this was saved').waitFor()
  await page.unroute('**/comments')
  await page.keyboard.press('ControlOrMeta+End')
  await page.keyboard.type(' and two')
  await page.keyboard.press('ControlOrMeta+Enter')
  await page.getByText('An earlier version of this did reach the server').waitFor()
  await page.locator('[data-comment]').getByText('One', { exact: true }).waitFor()
  expect(await (await editor('Comment')).innerText()).toBe('One and two')
  await page.keyboard.press('ControlOrMeta+Enter')
  await page.locator('[data-comment]').getByText('One and two').waitFor()
  expect(await server.ask(`select string_agg(body, ' / ' order by id) from comments`)).toBe('One / One and two')
})

test('whoever goes on typing while a comment is sent opens no menus, and has the focus again at once if it fails', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-26')
  await page.getByRole('button', { name: 'Write a comment' }).click()
  await editor('Comment')
  await page.keyboard.type('One')
  let answer = () => {}
  const held = new Promise<void>(done => (answer = done))
  await page.route('**/comments', async r => {
    if (r.request().method() !== 'POST') return r.continue()
    await held
    await r.abort()
  })
  const focused = page.evaluate(
    () =>
      new Promise(done => {
        const place = document.querySelector('[data-comment-line]')!
        const look = new MutationObserver(() => place.querySelector('[role=alert]')?.textContent && done(document.activeElement?.role))
        look.observe(place, { subtree: true, childList: true, attributes: true })
      }),
  )
  await page.keyboard.press('ControlOrMeta+Enter')
  await page.locator('[data-comment-line] [inert]').waitFor()
  await page.waitForTimeout(300)
  await page.keyboard.type('as')
  await page.waitForTimeout(500)
  expect(await page.getByRole('menu').count()).toBe(0)
  answer()
  expect(await focused).toBe('textbox')
  await page.keyboard.type(' and two')
  expect(await (await editor('Comment')).innerText()).toBe('One and two')
})

test('a long column scrolls below a hand that rests at its edge, and the marked place goes with it', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.setViewportSize({ width: 1280, height: 500 })
  await page.goto('/w/blue-door/p/OPS')
  const column = page.locator('[data-column]').first()
  await column.locator('[data-card]').first().waitFor()
  const area = column.locator('ol').locator('..')
  const from = (await column.locator('[data-card]').first().boundingBox())!
  const { y, height } = (await area.boundingBox())!
  await page.mouse.move(from.x + 40, from.y + 20)
  await page.mouse.down()
  await page.mouse.move(from.x + 40, y + height - 10, { steps: 3 })
  await expect.poll(() => area.evaluate(a => Math.round(a.scrollHeight - a.clientHeight - a.scrollTop)), patient).toBeLessThan(2)
  await expect.poll(() => column.locator('[data-card]').last().getAttribute('data-slot'), patient).toBe('')
  await page.keyboard.press('Escape')
  await page.mouse.up()
  await page.setViewportSize({ width: 1280, height: 720 })
})

test('a task whose answer was lost is created once', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.getByRole('button', { name: /in To do/ }).first().click()
  const field = page.locator('[data-column] form input')
  await field.fill('Only once')
  let n = 0
  await page.route('**/tasks', async r => { if (r.request().method() !== 'POST' || n++) return r.continue(); await r.fetch(); await r.abort() })
  await field.press('Enter')
  await expect.poll(() => field.inputValue()).toBe('Only once') // it is put back into the field
  await page.waitForTimeout(500)
  await field.press('Enter')
  await page.waitForTimeout(1500)
  expect(await server.ask(`select count(*)::text from tasks where title = 'Only once'`)).toBe('1')
})

test('a change by somebody else that nobody has seen is not overwritten in silence', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-4')
  await page.locator('[data-field=priority]').waitFor()
  await page.route(/\/(stream|changes)/, r => r.abort())
  await edit(4, { assignee_id: (await api<ProfileBody>(bob, 'GET', '/me')).id }) // Ann has not heard of it
  await page.getByText('No connection. Changes are not saved.').waitFor() // it moves the page, so not while something is pressed
  // The first change of Ann is slow. Meanwhile she makes the second one.
  await page.route('**/tasks/*', async r => { if (r.request().method() === 'PATCH') await new Promise(d => setTimeout(d, 2500)); await r.continue().catch(() => {}) })
  await page.locator('[data-field=priority]').click()
  await page.getByRole('menuitemradio', { name: 'Urgent' }).click()
  await page.locator('[data-field=assignee_id]').click()
  await page.getByRole('menuitemradio', { name: 'Ann Lee' }).click()
  await page.waitForTimeout(7000)
  expect(await server.ask(`select u.name from tasks t join auth.users u on u.id = t.assignee_id where number = 4`)).toBe('Bob Ray')
})

test('"Save" stays below the hand when somebody else changes the text in this moment', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-29')
  await page.getByRole('button', { name: 'Add a description' }).click()
  await editor('Description')
  await page.keyboard.type('From Ann')
  await page.getByRole('button', { name: 'Save', exact: true }).hover()
  await page.mouse.down()
  await edit(29, { description: 'From Bob' })
  await page.getByText('Somebody else has changed this text meanwhile.').waitFor()
  await page.mouse.up()
  await page.getByRole('dialog', { name: 'Bob Ray has changed this text too' }).waitFor()
})

test('"Undo" of my label leaves the label of somebody else', { timeout: 60_000 }, async () => {
  const { page } = ann
  const labels = (await api<{ items: { id: string; name: string }[] }>(bob, 'GET', `${w}/labels`)).items
  await page.goto('/w/blue-door/t/OPS-5')
  await page.locator('[data-field=label_ids]').waitFor()
  await page.route(/\/(stream|changes)/, r => r.abort())
  await edit(5, { labels_add: [labels.find(l => l.name === 'Water')!.id] })
  await page.getByText('No connection. Changes are not saved.').waitFor() // it moves the page, so not while something is pressed
  await page.locator('[data-field=label_ids]').click()
  await page.getByRole('menuitemcheckbox', { name: 'Roof' }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Undo' }).click()
  await page.waitForTimeout(2000)
  expect(await server.ask(`select coalesce(string_agg(l.name, ' '), 'none') from task_labels x join labels l on l.id = x.label_id join tasks t on t.id = x.task_id where t.number = 5`)).toBe('Water')
})

test('a filter that was removed stays away', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS?layout=list')
  await page.locator('[data-row]').first().waitFor()
  await page.locator('[data-add-filter]').click()
  await page.getByRole('menuitem', { name: 'Text' }).click()
  await page.getByRole('dialog').getByRole('searchbox').fill('Task 4')
  await page.getByRole('button', { name: 'Remove filter' }).click()
  await page.waitForTimeout(1500)
  expect(await page.locator('[data-condition]').allInnerTexts()).toEqual([])
})

test('a comment of 10 KB with many brackets of quotes leaves the task readable', { timeout: 60_000 }, async () => {
  const { page } = ann
  const t = await byNumber(1)
  await api(bob, 'POST', `${w}/tasks/${t.id}/comments`, { body: 'An ordinary comment' })
  await api(bob, 'POST', `${w}/tasks/${t.id}/comments`, { body: '>'.repeat(10_000) + 'x' })
  await page.goto('/w/blue-door/t/OPS-1')
  await page.waitForTimeout(4000)
  await describe(2, '>'.repeat(10_000) + 'x')
  await page.goto('/w/blue-door/t/OPS-2')
  await page.waitForTimeout(4000)
  await page.goto('/w/blue-door/t/OPS-1')
  await page.waitForTimeout(3000)
  expect(await page.getByText('An ordinary comment').count()).toBe(1)
})

test('a description of 8 KB does not stop the page for seconds', { timeout: 120_000 }, async () => {
  const { page } = ann
  await describe(3, '- '.repeat(3_000) + 'x')
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().waitFor()
  await page.evaluate(() => {
    const all: number[] = ((window as unknown as { long: number[] }).long = [])
    new PerformanceObserver(l => l.getEntries().forEach(e => all.push(Math.round(e.duration)))).observe({ entryTypes: ['longtask'] })
  })
  await page.getByText('Task 3', { exact: true }).click()
  await page.waitForTimeout(5000)
  const longest = Math.max(0, ...(await page.evaluate(() => (window as unknown as { long: number[] }).long)))
  expect(longest).toBeLessThan(1000)
})

test('"Undo" of a discarded comment keeps what is being written now', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-4')
  const write = async (text: string) => {
    await page.getByRole('button', { name: 'Write a comment' }).click()
    await editor('Comment')
    await page.keyboard.type(text)
  }
  await write('The old one')
  await page.getByRole('button', { name: 'Cancel' }).click()
  await write('The new one, much longer')
  await page.waitForTimeout(600)
  await page.getByRole('button', { name: 'Undo' }).click()
  await page.waitForTimeout(1000)
  const kept = (await page.locator('main').innerText()) + (await page.evaluate(() => JSON.stringify(localStorage)))
  expect(kept).toContain('The new one, much longer')
  expect(kept).toContain('The old one')
})

test('a description that could not be saved after the task was closed is told', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS?task=OPS-7')
  await page.getByRole('button', { name: 'Add a description' }).click()
  await editor('Description')
  await page.keyboard.type('Shut the valve')
  await page.waitForTimeout(600)
  await page.route('**/tasks/*', async r => { if (r.request().method() !== 'PATCH') return r.continue(); await new Promise(d => setTimeout(d, 1500)); await r.abort().catch(() => {}) })
  await page.getByRole('button', { name: 'Save' }).click()
  await page.locator('[data-close]').click()
  await page.waitForTimeout(3500)
  expect(await page.locator('[data-note=fault]').count()).toBe(1)
})

test('Enter that ends the writing of a Japanese word saves no title and runs no command', { timeout: 60_000 }, async () => {
  const { page } = ann
  // What Chrome sends on a Mac when Enter takes the word that the input method offers.
  const enter = (e: Element) => void e.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 229, isComposing: true, bubbles: true, cancelable: true }))
  await page.goto('/w/blue-door/t/OPS-8')
  await page.getByRole('button', { name: 'Task 8' }).click()
  const title = page.getByRole('textbox', { name: 'Title' })
  await title.fill('とうき')
  await title.evaluate(enter)
  await page.waitForTimeout(1000)
  const saved = await server.ask(`select title from tasks where number = 8`)
  await page.goto('/w/blue-door')
  await page.locator('main h1').waitFor()
  await page.keyboard.press('ControlOrMeta+k')
  const search = page.getByRole('combobox')
  await search.fill('Project')
  await page.getByRole('option').first().waitFor()
  await search.evaluate(enter)
  await page.waitForTimeout(1000)
  expect.soft(saved).toBe('Task 8')
  expect(await search.count()).toBe(1)
})

test('the search opens with Ctrl and K on a Russian keyboard', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door')
  await page.locator('main h1').waitFor()
  await page.evaluate(() => void document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'л', code: 'KeyK', ctrlKey: true, bubbles: true, cancelable: true })))
  await page.getByRole('combobox').waitFor({ timeout: 3000 })
})

test('the search finds by names, not by the digits of an id', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door')
  await page.locator('main h1').waitFor()
  await page.keyboard.press('ControlOrMeta+k')
  await page.getByRole('combobox').fill(project.id.slice(0, 4)) // such as 01a2
  await page.waitForTimeout(800)
  expect(await page.getByRole('option').count()).toBe(0)
})

test('a condition that the server takes does not break the bar', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto(`/w/blue-door/p/OPS?layout=list&filter=${encodeURIComponent('[{"field":"assignee","op":"empty","values":null}]')}`)
  await page.locator('[data-row]').first().waitFor()
  expect(await page.locator('[data-condition]').innerText()).toMatch(/Assignee/)
})

test('a line "[Mon]: closed" of a new task can be read', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().waitFor()
  await page.keyboard.press('c')
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Title').fill('Opening hours')
  await dialog.getByLabel('Description').fill('[Mon]: closed\n[Tue]: 8-12')
  await page.keyboard.press('ControlOrMeta+Enter')
  await page.getByRole('button', { name: 'Open', exact: true }).click()
  await page.getByRole('button', { name: 'Opening hours' }).waitFor()
  await page.waitForTimeout(1500)
  expect(await page.locator('main').innerText()).toContain('closed')
})

test('a card says "overdue" the morning after', { timeout: 60_000 }, async () => {
  const { page } = ann
  await server.put(`update tasks set due_date = date '2031-04-24' where number = 10`)
  await page.clock.install({ time: '2031-04-24T23:59:00' })
  await page.goto('/w/blue-door/p/OPS')
  const card = page.locator('[data-card]').filter({ hasText: 'OPS-10' })
  await card.waitFor()
  const before = await card.innerText()
  await page.clock.runFor(120_000)
  await page.waitForTimeout(500)
  const after = await card.innerText()
  expect(after).not.toBe(before)
})

test('a key whose menu could not load leaves the other keys alive', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().focus()
  await page.route('**/tasks/*-*', r => (r.request().method() === 'GET' ? r.abort() : r.continue()))
  await page.keyboard.press('s')
  await page.waitForTimeout(1500)
  await page.unroute('**/tasks/*-*')
  expect(await page.locator('[data-note=fault]').count()).toBe(1)
  await page.keyboard.press('ControlOrMeta+k')
  await page.waitForTimeout(1500)
  expect(await page.getByRole('combobox').count()).toBe(1)
})

test('a new title typed while the last task is on its way stays', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  await page.locator('[data-card]').first().waitFor()
  await page.keyboard.press('c')
  const title = page.getByRole('dialog').getByLabel('Title')
  await title.fill('The first')
  await page.route('**/tasks', async r => { await new Promise(d => setTimeout(d, 3000)); await r.continue().catch(() => {}) })
  await page.keyboard.press('Enter')
  await page.waitForTimeout(200)
  await page.keyboard.press('Escape')
  await page.waitForTimeout(500)
  await page.keyboard.press('c')
  await title.fill('The second')
  await page.waitForTimeout(4500)
  if (!(await page.getByRole('dialog').count())) await page.keyboard.press('c')
  await page.waitForTimeout(500)
  const open = await page.getByRole('dialog').count()
  expect(open).toBe(1)
  expect(await title.inputValue()).toBe('The second')
})

test('an older draft of a comment does not replace the newer text in silence', { timeout: 60_000 }, async () => {
  const { page } = ann
  const t = await byNumber(13)
  const c = await api<{ id: string }>(ann, 'POST', `${w}/tasks/${t.id}/comments`, { body: 'First' })
  await page.goto('/w/blue-door/t/OPS-13')
  await page.getByRole('button', { name: /comment of/i }).click()
  await page.getByRole('menuitem', { name: /edit|change/i }).click()
  await editor('Comment')
  await page.keyboard.type(' draft')
  await expect.poll(() => page.evaluate(() => JSON.stringify(localStorage))).toContain('First draft')
  await api(ann, 'PATCH', `${w}/comments/${c.id}`, { body: 'Written on the phone' })
  await page.goto('/w/blue-door/t/OPS-13')
  await page.locator('[data-comment]').getByText('Written on the phone').waitFor()
  await page.getByText('You have an unsaved text').waitFor()
  await page.getByRole('button', { name: 'Continue' }).click()
  expect(await (await editor('Comment')).innerText()).toBe('First draft')
  await page.getByRole('button', { name: 'Cancel' }).click()
  await page.locator('[data-comment]').getByText('Written on the phone').waitFor()
  await page.getByRole('button', { name: 'Undo' }).click()
  expect(await (await editor('Comment')).innerText()).toBe('First draft')
})

test('the box says why it does nothing in a project without a status "done"', { timeout: 60_000 }, async () => {
  const { page } = ann
  await server.put(`update tasks set assignee_id = (select id from auth.users where name = 'Ann Lee') where number = 15`)
  await server.put(`update statuses set category = 'in_progress' where category = 'done'`)
  await page.goto('/w/blue-door')
  await page.locator('[data-task-row="OPS-15"]').getByRole('checkbox').click()
  await page.waitForTimeout(1500)
  expect(await page.locator('[data-note]').count()).toBe(1)
})

test('who has lost the project is marked on their tasks', { timeout: 60_000 }, async () => {
  const { page } = ann
  const mine = await api<ProfileBody>(bob, 'GET', '/me')
  await edit(9, { assignee_id: mine.id })
  await page.goto('/w/blue-door/p/OPS')
  const card = page.locator(`[data-card]`).filter({ hasText: 'OPS-9' }).first()
  await card.getByText('Assigned to Bob Ray', { exact: true }).waitFor()
  await server.put(`insert into project_members (workspace_id, project_id, user_id, role) select p.workspace_id, p.id, u.id, 'manager' from projects p, auth.users u where u.name = 'Ann Lee' on conflict do nothing`)
  await server.put(`update projects set visibility = 'private'`)
  try {
    await page.goto('/w/blue-door/t/OPS-9')
    await page.locator('[data-field=assignee_id]').getByText('No access').waitFor()
    await page.goto('/w/blue-door/p/OPS')
    await card.getByText('Assigned to Bob Ray, who has no access any more').waitFor()
  } finally {
    await server.put(`update projects set visibility = 'workspace'`)
  }
})

const kept = () => ann.page.evaluate(() => JSON.stringify({ ...localStorage }))
/** Within the app, so that the page is not loaded again. */
async function go(key: string) {
  await ann.page.evaluate(to => {
    history.pushState({}, '', to)
    dispatchEvent(new PopStateEvent('popstate', { state: {} }))
  }, `/w/blue-door/t/${key}`)
  await ann.page.getByText(key.replace('OPS-', 'Task '), { exact: true }).first().waitFor()
}

test('"Undo" after coming back to the task does not destroy what was written since', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-27')
  const write = async (text: string) => {
    await page.getByRole('button', { name: 'Add a description', exact: true }).click()
    await editor('Description')
    await page.keyboard.type(text)
  }
  await write('FIRST')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  const undo = page.getByRole('button', { name: 'Undo', exact: true })
  await undo.waitFor()
  await undo.hover()
  await go('OPS-30')
  await go('OPS-27')
  await write('SECOND')
  await expect.poll(() => kept(), patient).toContain('SECOND')
  await undo.click()
  await expect.poll(async () => (await editor('Description')).innerText()).toMatch(/FIRST\s+SECOND/)
  await go('OPS-30')
  await new Promise(done => setTimeout(done, 600))
  expect(await kept()).toContain('SECOND')
})

test('a comment that is refused as another one after its task was left stays as a draft', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-28')
  await page.getByRole('button', { name: /Write a comment/ }).click()
  const box = page.getByRole('textbox', { name: 'Comment', exact: true })
  await editor('Comment')
  await page.keyboard.type('ALPHA')
  let release = () => {}
  const held = new Promise<void>(done => (release = done))
  let times = 0
  await page.route('**/comments', async r => {
    if (r.request().method() !== 'POST') return r.continue()
    const response = await r.fetch()
    if (++times === 1) return r.abort() // it has arrived, but its answer has not
    await held
    await r.fulfill({ response })
  })
  const send = page.locator('[data-comment-line] button').filter({ hasText: /^(Send|Comment)/ })
  await send.click()
  await expect.poll(() => times, patient).toBe(1)
  await page.locator('[data-comment-line] [role=alert]').getByText(/\w/).first().waitFor()
  await box.click()
  await page.keyboard.press('End')
  await page.keyboard.type(' BETA')
  await expect.poll(() => kept(), patient).toContain('ALPHA BETA')
  await send.click()
  await expect.poll(() => times, patient).toBe(2)
  await go('OPS-30')
  release()
  await page.locator('[data-note=fault]').waitFor()
  expect(await kept()).toContain('ALPHA BETA')
})

test('closing a task gives the focus back to its card', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS')
  const card = page.locator('[data-card]').nth(2)
  await card.click()
  await page.locator('aside h1, aside h2').first().waitFor()
  await page.keyboard.press('Escape')
  await expect.poll(() => page.locator('aside').count()).toBe(0)
  await expect.poll(() => page.evaluate(() => document.activeElement?.getAttribute('data-card'))).toBe(await card.getAttribute('data-card'))
})

test('a new project whose answer was lost is made once', { timeout: 60_000 }, async () => {
  const { page } = ann
  let times = 0
  await page.route('**/projects', async r => {
    if (r.request().method() !== 'POST' || ++times > 1) return r.continue()
    await r.fetch()
    await r.abort()
  })
  await page.goto('/w/blue-door/projects')
  await page.getByRole('button', { name: 'Create project' }).first().click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox').first().fill('Lost answer')
  await dialog.getByRole('button', { name: 'Create project' }).click()
  await dialog.getByRole('alert').getByText(/\w/).first().waitFor()
  await dialog.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('heading', { name: 'Lost answer' }).waitFor()
})
