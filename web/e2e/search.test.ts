import type { Route } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 6)
  await server.project('WEB', 3)
  const task = (key: string, number: number) => `project_id = (select id from projects where key = '${key}') and number = ${number}`
  await server.put(`update tasks set title = 'Größe der Pumpe 😀 prüfen', description = '${'wörd 😀 '.repeat(200)} the valve <b>leaks</b> ${'more '.repeat(200)}' where ${task('OPS', 1)}`)
  await server.put(`update tasks set title = 'Valve ordered', assignee_id = created_by where ${task('WEB', 2)}`)
  await server.put(`insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, created_by, 'No valve here' from tasks where ${task('OPS', 5)}`)
  ann = await server.signIn('ann@example.com', '/w/blue-door')
}, 120_000)
afterAll(() => server.stop())

const hits = () => ann.page.locator('[data-hit]').evaluateAll(all => all.map(e => (e as HTMLElement).dataset.hit).join(' '))
const marks = () => ann.page.locator('[data-hit] mark').allInnerTexts()

test('the page: words, filters, marks and a key, with keys alone at 320 px', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.setViewportSize({ width: 320, height: 640 })
  await page.goto('/w/blue-door/search')
  await ann.sees('All words must occur')
  await ann.field('Words, a key or a number', 'valve')
  await expect.poll(hits).toBe('WEB-2 OPS-1 OPS-5') // title, description, comment
  expect(await marks()).toEqual(['Valve', 'valve', 'valve'])
  await ann.sees('3 tasks')
  expect(await page.locator('[data-hit=OPS-1] [data-passage]').innerText()).toContain('the valve <b>leaks</b> more')
  expect(new URL(page.url()).search).toBe('?q=valve')

  await ann.to(page.getByLabel('Assignee'))
  await page.keyboard.type('Ann')
  await expect.poll(hits).toBe('WEB-2')
  await ann.to(page.getByRole('combobox', { name: 'Project', exact: true }))
  await page.keyboard.type('Project OPS')
  await ann.sees('No task contains “valve” with these filters')
  await page.reload()
  await ann.sees('No task contains “valve” with these filters')
  await ann.button('Search everything')
  await expect.poll(hits).toBe('WEB-2 OPS-1 OPS-5')

  await ann.field('Words, a key or a number', 'größe pum')
  await expect.poll(marks).toEqual(['Größe', 'Pumpe'])
  await ann.link('Größe der Pumpe 😀 prüfen')
  await ann.arrives('**/w/blue-door/t/OPS-1')
  await page.goBack()
  await expect.poll(() => page.getByLabel('Words, a key or a number').inputValue()).toBe('größe pum')
  await ann.field('Words, a key or a number', 'cartrige')
  await ann.sees('No task contains “cartrige”. Check the spelling.')
  await ann.field('Words, a key or a number', '1 2 3 4 5 6 7 8 9')
  await ann.sees('Search for eight words at most')
  await ann.field('Words, a key or a number', '6') // only OPS has so many
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/t/OPS-6')
  await page.setViewportSize({ width: 1280, height: 720 })
  expect(ann.faults).toEqual([])
})

test('Ctrl and K finds what no page has loaded, and leads to the page', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/search?q=ordered')
  await expect.poll(hits).toBe('WEB-2')
  const dialog = page.getByRole('dialog')
  await ann.press('ControlOrMeta+k')
  await dialog.getByRole('combobox').waitFor()
  await page.keyboard.type('valve leaks')
  await dialog.getByRole('option', { name: 'Größe der Pumpe' }).waitFor()
  await ann.press('ArrowDown')
  await ann.press('Enter')
  await page.waitForURL(url => url.searchParams.get('q') === 'valve leaks')
  await expect.poll(hits).toBe('OPS-1')
  expect(await page.getByLabel('Words, a key or a number').inputValue()).toBe('valve leaks')

  await expect.poll(() => dialog.count()).toBe(0)
  await ann.press('ControlOrMeta+k')
  await dialog.getByRole('combobox').waitFor()
  await page.keyboard.type('leaks')
  await dialog.getByRole('option', { name: 'Größe der Pumpe' }).waitFor()
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/t/OPS-1')
  expect(ann.faults).toEqual([])
})

test('an answer that comes late does not replace a newer one', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/search')
  const late: (() => Promise<void>)[] = []
  const isLate = (url: URL) => url.pathname.endsWith('/search') && url.searchParams.get('q') === 'ordered'
  const hold = (route: Route) => void late.push(() => route.continue().catch(() => undefined)) // the page may have hung up
  await page.route(isLate, hold)
  const field = page.getByLabel('Words, a key or a number')
  await field.fill('ordered')
  await expect.poll(() => late.length).toBe(1)
  await field.fill('leaks')
  await expect.poll(hits).toBe('OPS-1')
  await late[0]!()
  await page.waitForTimeout(500)
  expect(await hits()).toBe('OPS-1')

  await ann.press('ControlOrMeta+k')
  const box = page.getByRole('dialog').getByRole('combobox')
  await box.fill('ordered')
  await expect.poll(() => late.length).toBe(2)
  await box.fill('leaks')
  await page.getByRole('option', { name: 'Größe der Pumpe' }).waitFor()
  await late[1]!()
  await page.waitForTimeout(500)
  expect(await page.getByRole('option', { name: 'Valve ordered' }).count()).toBe(0)
  await page.unroute(isLate, hold)
  expect(ann.faults).toEqual([])
})
