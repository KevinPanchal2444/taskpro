import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import type { Condition, StatusItem, TaskItem } from '../gen/types'
import { dayAt, matches, order, type Around } from './filter'

type Sample = Record<'id' | 'project' | 'status' | 'type' | 'created_by', string> & { status_category: StatusItem['category']; labels: string[]; assignee: string | null; parent: string | null }
const samples = JSON.parse(readFileSync(new URL('../../../../testdata/filters.json', import.meta.url), 'utf8')) as {
  me: string
  now: string
  timezone: string
  tasks: (Sample & Partial<TaskItem>)[]
  cases: { name: string; filter: Condition[]; matches: string[] }[]
}

const task = (t: Partial<TaskItem>) => ({ deleted_at: null, rank: 'V', number: 1, key: 'OPS-1', label_ids: [], ...t }) as unknown as TaskItem
const tasks = samples.tasks.map(t =>
  task({ ...t, project_id: t.project, status_id: t.status, type_id: t.type, assignee_id: t.assignee, parent_id: t.parent, label_ids: t.labels }),
)
const around: Around = {
  me: samples.me,
  now: new Date(samples.now),
  timezone: samples.timezone,
  categoryOf: status => samples.tasks.find(t => t.status === status)?.status_category,
  isArchived: () => false,
}

const isText = (c: { filter: Condition[] }) => c.filter.some(f => f.field === 'text')

test.each(samples.cases.filter(c => !isText(c)))('$name', ({ filter, matches: ids }) => {
  expect(tasks.filter(t => matches(filter, t, around)).map(t => t.id)).toEqual(ids)
})

test('only the server knows about texts, unless something else decides', () => {
  const text = { field: 'text', op: 'contains', values: ['pump'] }
  expect(matches([text], tasks[0]!, around)).toBeUndefined()
  expect(matches([text, { field: 'type', op: 'in', values: ['none'] }], tasks[0]!, around)).toBe(false)
})

test('what the browser does not know yet, it does not guess', () => {
  const unknown = { ...around, categoryOf: () => undefined, isArchived: () => undefined }
  const open = { field: 'status_category', op: 'not_in', values: ['done'] }
  const shop = { field: 'project', op: 'in', values: ['shop'] }
  expect(matches([open, shop], tasks[0]!, unknown)).toBeUndefined()
  expect(matches([], tasks[0]!, unknown)).toBeUndefined()
  expect(matches([shop], tasks[0]!, unknown)).toBe(true)
})

test('tasks in the bin and in archived projects are in no list, unless the filter names the project', () => {
  const archived = { ...around, isArchived: () => true }
  expect(matches([], tasks[0]!, archived)).toBe(false)
  expect(matches([{ field: 'project', op: 'in', values: ['shop'] }], tasks[0]!, archived)).toBe(true)
  expect(matches([], task({ ...tasks[0], deleted_at: '2027-03-01T00:00:00Z' }), around)).toBe(false)
})

test('a day begins at another moment in each time zone', () => {
  const moment = new Date('2027-03-10T20:00:00Z')
  expect(['America/New_York', 'Europe/London', 'Asia/Kolkata', 'Pacific/Kiritimati'].map(zone => dayAt(moment, zone))).toEqual([
    '2027-03-10',
    '2027-03-10',
    '2027-03-11',
    '2027-03-11',
  ])
})

const one = [{ field: 'project', op: 'in', values: ['shop'] }]
test.each([
  ['the manual order by its bytes, then the id', one, undefined, [{ id: 'b', rank: 'a' }, { id: 'a', rank: 'V' }, { id: 'c', rank: 'a' }, { id: 'd', rank: 'Vz' }], 'a d b c'],
  ['without one project the latest change', [], undefined, [{ id: 'a', updated_at: '2027-03-10T18:00:05.1Z' }, { id: 'b', updated_at: '2027-03-10T18:00:05.12Z' }, { id: 'c', updated_at: '2027-03-10T18:00:05Z' }], 'b a c'],
  ['empty last upwards', one, [{ field: 'due_date', direction: 'asc' }], [{ id: 'a', due_date: null }, { id: 'b', due_date: '2027-03-02' }, { id: 'c', due_date: '2027-03-01' }], 'c b a'],
  ['empty last downwards', one, [{ field: 'due_date', direction: 'desc' }], [{ id: 'a', due_date: null }, { id: 'b', due_date: '2027-03-02' }, { id: 'c', due_date: '2027-03-01' }], 'b c a'],
  ['numbers of keys as numbers', [], [{ field: 'key', direction: 'asc' }], [{ id: 'a', key: 'OPS-10', number: 10 }, { id: 'b', key: 'OPS-9', number: 9 }, { id: 'c', key: 'OP-11', number: 11 }], 'c b a'],
  ['a second level', [], [{ field: 'priority', direction: 'desc' }, { field: 'key', direction: 'desc' }], [{ id: 'a', priority: 1, number: 5 }, { id: 'b', priority: 3, number: 1 }, { id: 'c', priority: 1, number: 7 }], 'b c a'],
] as const)('sorts: %s', (_, filter, sort, some, want) => {
  const sorted = some.map(t => task(t as Partial<TaskItem>)).sort(order(filter as unknown as Condition[], sort as never))
  expect(sorted.map(t => t.id).join(' ')).toBe(want)
})
