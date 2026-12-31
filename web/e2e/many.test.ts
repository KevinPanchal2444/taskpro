import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

const box = ({ page }: Somebody, key: string) => page.getByRole('checkbox', { name: new RegExp(`^${key} `) })
const tasks = (what: string) => server.ask(`select string_agg(${what}, ' ' order by number) from tasks where number <= 5`)

test('several tasks are chosen, changed, changed back and put into the bin', { timeout: 120_000 }, async () => {
  await server.project('OPS', 450)
  const ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=list')
  const bob = await server.signIn('bob@example.com', '/w/blue-door/t/OPS-2')
  const { page } = ann
  await page.getByRole('grid').waitFor()

  // Three of them: with the keys, and with Shift all between two.
  await ann.button('Choose tasks')
  await ann.sees('Choose tasks with the boxes')
  const bar = page.locator('[data-many]')
  expect(await bar.getByRole('button', { name: 'Priority' }).isDisabled(), 'nothing is chosen yet').toBe(true)
  await ann.to(page.getByRole('link', { name: 'Task 1', exact: true }))
  for (const key of ['ArrowLeft', 'ArrowLeft', 'Space']) await ann.press(key)
  await ann.sees('1 task chosen')
  await box(ann, 'OPS-3').click({ modifiers: ['Shift'] })
  await ann.sees('3 tasks chosen')
  const pick = async (field: string, value: string) => {
    await ann.to(bar.getByRole('button', { name: field, exact: true }))
    await ann.press('Enter')
    await ann.choose(value)
  }
  expect(await tasks('priority::text')).toBe('1 2 3 4 0')
  await pick('Priority', 'Urgent')
  await ann.sees('3 tasks were changed')
  await expect.poll(() => tasks('priority::text')).toBe('4 4 4 4 0')
  await expect.poll(() => page.locator('[data-row]').filter({ has: page.getByText(/^OPS-[1-4]$/) }).filter({ hasText: 'Urgent' }).count()).toBe(4)

  // Bob changes one of them. Undo gives the others back what each of them had, and leaves his alone.
  await expect.poll(() => bob.page.locator('[data-field="priority"]').innerText()).toContain('Urgent')
  await bob.to(bob.page.locator('[data-field="priority"]'))
  await bob.press('Enter')
  await bob.choose('Low')
  await bob.sees('Priority of OPS-2: Low')
  await ann.button('Undo')
  await ann.sees('2 tasks are as before. One was left out, because it was changed again since.')
  expect(await tasks('priority::text')).toBe('1 1 3 4 0')

  // A label goes on all of them and off again. Who does them, and when. Only what the page knows can be taken back.
  await page.locator('[data-row]').filter({ has: page.getByText('OPS-2', { exact: true }) }).filter({ hasText: 'Low' }).waitFor()
  await ann.to(bar.getByRole('button', { name: 'Labels', exact: true }))
  await ann.press('Enter')
  await page.getByRole('menuitemcheckbox', { name: 'Water' }).press('Enter') // the menu stays, for the next one
  await expect.poll(() => tasks('(select count(*) from task_labels where task_id = tasks.id)::text')).toBe('1 1 1 0 0')
  await ann.press('Escape')
  await ann.button('Undo')
  await expect.poll(() => tasks('(select count(*) from task_labels where task_id = tasks.id)::text')).toBe('0 0 0 0 0')
  await pick('Assignee', 'Bob')
  await expect.poll(() => tasks('(assignee_id is not null)::text')).toBe('true true true false false')

  // Into the bin and back.
  await ann.to(bar.getByRole('button', { name: 'Put into the bin' }))
  await ann.press('Enter')
  await ann.sees('3 tasks are in the bin for 30 days')
  await expect.poll(() => tasks('(deleted_at is null)::text')).toBe('false false false true true')
  await ann.sees('Choose tasks with the boxes')
  await expect.poll(() => bar.getByRole('button', { name: 'Done' }).evaluate(e => e === document.activeElement), { message: 'the pressed button can do nothing any more' }).toBe(true)
  const undo = page.getByRole('button', { name: 'Undo', exact: true })
  await expect.poll(() => undo.count(), { message: 'the message before has gone' }).toBe(1)
  await ann.button('Undo')
  await ann.sees('3 tasks are as before.')
  expect(await tasks('(deleted_at is null)::text')).toBe('true true true true true')

  // All 450, of which the page has loaded the first hundred. They go in three steps.
  await ann.button('Choose all 450')
  await ann.sees('450 tasks chosen')
  await pick('Status', 'Done')
  await ann.sees('300 tasks were changed') // the numbers, because the message before stays for a moment
  expect(await server.ask(`select count(*)::text from tasks t join statuses s on s.id = t.status_id where s.name = 'Done'`)).toBe('450')
  await ann.button('Undo')
  await ann.sees('300 tasks are as before.')
  expect(await server.ask(`select string_agg(n::text, ' ' order by name) from (select s.name, count(*) n from tasks t join statuses s on s.id = t.status_id group by s.name) x`)).toBe('150 150 150')
  await ann.to(bar.getByRole('button', { name: 'Done' }))
  await ann.press('Enter')
  await expect.poll(() => bar.count()).toBe(0)
  expect(await page.getByRole('button', { name: 'Choose tasks' }).evaluate(e => e === document.activeElement)).toBe(true)
  expect([...ann.faults, ...bob.faults]).toEqual([])
})
