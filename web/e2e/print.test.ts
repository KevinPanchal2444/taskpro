import { readFileSync } from 'node:fs'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 140)
  await server.put(`update tasks set description = 'Shut the valve in the *cellar* first.', assignee_id = created_by where number = 3`)
  await server.put(`insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, created_by, 'The key hangs in the office.' from tasks where number = 3`)
  ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=list&filter=%5B%7B%22field%22%3A%22priority%22%2C%22op%22%3A%22not_in%22%2C%22values%22%3A%5B0%5D%7D%5D')
}, 120_000)
afterAll(() => server.stop())

/** What an A4 sheet with a margin of 1 cm has room for. */
const sheet = { width: 718, height: 1047 }

/** What stands on the paper, as the browser arranges it for that. */
async function paper({ page }: Somebody, name: string) {
  // The file itself, because the browser counts the sheets before it has drawn everything. Only Chromium makes one. For
  // whoever wants to see it too: a folder.
  const isChromium = page.context().browser()!.browserType().name() === 'chromium'
  const file = isChromium && (await page.pdf({ ...(process.env.TASKPRO_PICTURES && { path: `${process.env.TASKPRO_PICTURES}/${name}.pdf` }), width: 794, height: 1123, margin: { top: 38, bottom: 38, left: 38, right: 38 } }))
  const sheets = file ? Number(/\/Count (\d+)/.exec(file.toString('latin1'))![1]) : Infinity
  // In the order of the browser. A window that is narrow before it is paper would be a phone.
  await page.evaluate(() => dispatchEvent(new Event('beforeprint')))
  await page.emulateMedia({ media: 'print' })
  await page.setViewportSize({ width: sheet.width, height: sheet.height })
  const seen = await page.evaluate(() => {
    const box = document.documentElement
    return {
      text: document.body.innerText,
      height: Math.max(...[...document.querySelectorAll('[role=row], [data-comment]')].map(e => e.getBoundingClientRect().bottom)),
      sheet: box.scrollHeight,
      tooWide: box.scrollWidth - box.clientWidth,
      ink: getComputedStyle(document.body).getPropertyValue('--ink'),
    }
  })
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.emulateMedia({ media: null })
  await page.evaluate(() => dispatchEvent(new Event('afterprint')))
  return { ...seen, sheets }
}

test('a list and a task are printed as ink on white, whole, with address and date', { timeout: 90_000 }, async () => {
  const { page } = ann
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'))
  await page.locator('[data-row]').first().waitFor()
  const drawn = await page.locator('[data-row]').count()
  expect(drawn, 'on the screen only what can be seen').toBeLessThan(60)
  const list = await paper(ann, 'list')
  for (const what of ['Project OPS', 'Priority', 'Task 1\n', 'Title', '/w/blue-door/p/OPS?layout=list', String(new Date().getFullYear())]) expect(list.text).toContain(what)
  for (const what of ['Filter\n', 'My work', 'New task', 'Columns', 'Calendar', 'Save as view']) expect(list.text).not.toContain(what)
  expect(list.text).toContain('Only the first 100 tasks are printed')
  expect(list.text.match(/OPS-\d+/g)?.length, 'every task that is loaded').toBe(100)
  expect(list.height, 'the page is as long as its rows').toBeLessThanOrEqual(list.sheet)
  expect(list.height).toBeGreaterThan(2000)
  expect(list.tooWide).toBeLessThanOrEqual(0)
  expect(list.sheets, 'the file is as long as the page').toBeGreaterThanOrEqual(Math.ceil(list.sheet / sheet.height))
  expect(list.text).toMatch(/\nHigh\n/)
  expect(list.text, 'the columns that somebody has chosen, also on a narrow sheet').toMatch(/Key\s+Title\s+Status\s+Priority\s+Assignee\s+Due/)
  expect(list.ink).toBe((JSON.parse(readFileSync('../design/tokens.json', 'utf8')) as { colours: { ink: { light: string } } }).colours.ink.light)
  await expect.poll(() => page.locator('[data-row]').count(), { message: 'after that the page is as before' }).toBe(drawn)

  for (const [address, name] of [['/w/blue-door/p/OPS?layout=list&task=OPS-3', 'beside'], ['/w/blue-door/t/OPS-3', 'task']] as const) {
    await page.goto(address)
    await page.locator('[data-comment]').waitFor()
    const task = await paper(ann, name)
    for (const what of ['OPS-3', 'Task 3', 'Assignee', 'Ann Lee', 'Shut the valve', 'The key hangs in the office.', address]) expect(task.text, name).toContain(what)
    for (const what of ['Write a comment', 'Add a label', 'Add files', 'Comments only', 'Edit', 'My work', 'Task 4', 'Subtasks', 'Files', 'Labels', 'Start']) expect(task.text, name).not.toContain(what)
    expect(task.tooWide, name).toBeLessThanOrEqual(0)
  }
  expect(ann.faults).toEqual([])
})
