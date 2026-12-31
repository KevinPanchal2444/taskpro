import { afterAll, beforeAll, expect, test } from 'vitest'
import type { Condition } from '../src/api/gen/types'
import type { ProjectBody } from '../src/api/gen/types'
import { factsOf, fieldsFor, opsOf, type FieldName } from '../src/features/filter/fields'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=list')
}, 120_000)
afterAll(() => server.stop())

const filterOf = ({ page }: Somebody) => JSON.parse(new URL(page.url()).searchParams.get('filter') ?? '[]') as Condition[]
const add = async (field: string) => {
  await ann.button('Filter')
  await ann.choose(field)
  await ann.page.getByRole('dialog').waitFor()
}
/** What only a screen reader is told: how many there are now, because the focus stays where it is. */
const hears = ({ page }: Somebody, text: string) => expect.poll(() => page.locator('.sr-only[aria-live]').innerText()).toBe(text)
const conditions = ({ page }: Somebody) => page.locator('[data-condition]').allInnerTexts()
const count = ({ page }: Somebody) => page.getByRole('row').count().then(n => n - 1)

/** For each kind of value the keys that set one, and how the condition reads then. */
const settings: Record<Exclude<FieldName, 'project'>, { name: string; keys?: string[]; says?: RegExp }> = {
  status: { name: 'Status', keys: ['Tab', 'Space'], says: /To do/ },
  status_category: { name: 'Progress', keys: ['Tab', 'Space'], says: /Backlog/ },
  assignee: { name: 'Assignee', keys: ['Tab', 'Space', 'Tab', 'Space'], says: /me or Ann Lee/ },
  priority: { name: 'Priority', keys: ['Tab', 'Space'], says: /Urgent/ },
  due_date: { name: 'Due date', keys: ['Tab', 'ArrowDown'], says: /tomorrow/ },
  start_date: { name: 'Start date', says: /today/ },
  label: { name: 'Labels', keys: ['Tab', 'Space', 'Tab', 'Space'], says: /Roof (or|and) Water|Water (or|and) Roof/ },
  type: { name: 'Type', keys: ['Tab', 'Space'], says: /Task/ },
  text: { name: 'Text', keys: ['Tab', 'T', 'a', 's', 'k', 'Enter'], says: /“Task”/ },
  created_by: { name: 'Author', keys: ['Tab', 'Space'], says: /me/ },
  parent: { name: 'Parent', keys: ['Tab', 'O', 'P', 'S', '-', '3', 'Enter'], says: /OPS-3 Task 3/ },
  created_at: { name: 'Created', says: /today/ },
  updated_at: { name: 'Changed', says: /today/ },
  completed_at: { name: 'Finished', says: /today/ },
}

test('each field and each condition with the keyboard', { timeout: 180_000 }, async () => {
  const { page } = ann
  await page.getByRole('grid').waitFor()
  for (const field of fieldsFor({ fields: [] } as unknown as ProjectBody)) {
    const { name, keys = [], says } = settings[field as 'status']
    await add(name)
    const how = page.getByRole('dialog').getByLabel('Condition')
    await expect.poll(() => how.evaluate(e => e === document.activeElement)).toBe(true)
    for (const key of keys) await ann.press(key)
    for (const [at, op] of opsOf(factsOf(field)!).entries()) {
      if (at) {
        await ann.to(how)
        await ann.press('ArrowDown')
      }
      await expect.poll(() => filterOf(ann), { message: `${field} ${op}` }).toEqual([expect.objectContaining({ field, op })])
      const hasNone = op === 'empty' || op === 'not_empty'
      expect(filterOf(ann)[0]!.values?.length ?? 0, `${field} ${op}`).toBeGreaterThanOrEqual(hasNone ? 0 : 1)
      if (!hasNone) expect((await conditions(ann))[0], `${field} ${op}`).toMatch(says!)
      // The server takes it: there are tasks, or none that match.
      await page.getByRole('grid').or(page.getByText('No task matches')).first().waitFor()
      expect(await page.locator('[data-wrong]').count(), `${field} ${op}`).toBe(0)
    }
    await ann.button('Remove filter')
    await expect.poll(() => filterOf(ann)).toEqual([])
    await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('Filter')
  }
  expect(ann.faults).toEqual([])
})

test('a colleague sees the same with the address, on the board and in the list', { timeout: 60_000 }, async () => {
  const { page } = ann
  await add('Priority')
  await ann.press('Tab')
  await ann.press('Space')
  await ann.press('Escape')
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('Priority: Urgent')
  await add('Status')
  await ann.press('Escape') // Without a value it says nothing, and goes.
  await expect.poll(() => conditions(ann)).toEqual(['Priority: Urgent'])
  await add('Text')
  await ann.press('Tab')
  await page.keyboard.type('Task 4')
  await ann.press('Escape') // at once, before anything was asked
  await expect.poll(() => conditions(ann)).toEqual(['Priority: Urgent', 'Text contains “Task 4”'])
  await expect.poll(() => count(ann)).toBe(1)
  await hears(ann, '1 task')

  const bob = await server.signIn('bob@example.com', new URL(page.url()).pathname + new URL(page.url()).search)
  await expect.poll(() => count(bob)).toBe(1)
  expect(await conditions(bob)).toEqual(await conditions(ann))
  await bob.link('Board')
  await expect.poll(() => bob.page.locator('[data-card]').allInnerTexts().then(all => all.map(t => /OPS-\d+/.exec(t)?.[0]))).toEqual(['OPS-4'])
  await bob.button('Clear filter')
  await expect.poll(() => bob.page.locator('[data-card]').count()).toBeGreaterThan(5)
  await hears(bob, '12 tasks')
  await ann.button('Clear filter')
  await expect.poll(() => count(ann)).toBe(12)
  expect([...ann.faults, ...bob.faults]).toEqual([])
})

test('a broken address says which condition is wrong, and it can be repaired there', { timeout: 60_000 }, async () => {
  const { page } = ann
  const open = (filter: unknown, more = '&layout=list') => page.goto(`/w/blue-door/p/OPS?filter=${encodeURIComponent(typeof filter === 'string' ? filter : JSON.stringify(filter))}${more}`)
  const right = { field: 'priority', op: 'in', values: [4] }
  for (const [filter, at, message] of [
    [[right, { field: 'colour', op: 'in', values: ['red'] }], 1, 'colour: This field does not exist'],
    [[{ field: 'priority', op: 'before', values: [4] }, right], 0, 'Priority: This field does not know this condition'],
    [[right, right, { field: 'status', op: 'in', values: ['nothing'] }], 2, 'Status: ?: This is not an id'],
    ['nonsense', 0, '?: This field does not exist'],
  ] as const)
    for (const more of ['&layout=list', '']) {
      await open(filter, more)
      await page.locator('[data-wrong]').waitFor()
      expect(await page.locator('[data-condition]').evaluateAll(all => all.flatMap((e, i) => (e.hasAttribute('data-wrong') ? [i] : [])))).toEqual([at])
      await ann.sees(message)
    }
  await open([right, { field: 'status', op: 'in', values: ['nothing'] }])
  await ann.button('Status: ?')
  await page.getByRole('dialog').waitFor()
  await ann.press('Tab')
  await ann.press('Space')
  await expect.poll(() => page.locator('[data-wrong]').count()).toBe(0)
  expect(await conditions(ann)).toEqual(['Priority: Urgent', 'Status: To do'])
  await page.getByRole('grid').or(page.getByText('No task matches')).first().waitFor()
  // Going back in the browser takes what stands in the address, not what was set here.
  await page.goBack()
  await expect.poll(() => conditions(ann)).not.toEqual(['Priority: Urgent', 'Status: To do'])
})
