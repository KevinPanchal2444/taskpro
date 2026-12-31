import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import type { ProjectBody } from '../../api/gen/types'
import { allFields, factsOf, fields, isComplete, newCondition, opsOf, withOp } from './fields'

test('the fields and their conditions are those of the server', () => {
  const source = readFileSync('../server/internal/filter/filter.go', 'utf8')
  const table = /var fields = map\[string\]field\{\n(.*?)\n\}/s.exec(source)![1]!
  const rows = [...table.matchAll(/"(\w+)":\s+\{(\w+), "[^"]*", (true|false)\}/g)].map(([, name, kind, empty]) => [name!, kind!, empty === 'true'] as const)
  expect(allFields.toSorted()).toEqual(rows.map(([name]) => name).toSorted())
  const ops: Record<string, string> = { labels: 'any_of all_of none_of', days: 'before not_before after on between', moments: 'before not_before after between', text: 'contains' }
  for (const [name, kind, mayBeEmpty] of rows)
    expect(opsOf(factsOf(name)!).join(' '), name).toBe(`${ops[kind] ?? 'in not_in'}${mayBeEmpty ? ' empty not_empty' : ''}`)
})

test('another word for how keeps the values that make sense there', () => {
  const due = newCondition('due_date', fields.due_date)
  expect(due).toEqual({ field: 'due_date', op: 'before', values: ['today'] })
  const between = withOp({ ...due, values: ['today+7'] }, 'between', fields.due_date)
  expect(between.values).toEqual(['today+7', 'today+7'])
  expect(withOp({ ...between, values: ['today', 'today+7'] }, 'on', fields.due_date).values).toEqual(['today'])
  expect(withOp(between, 'empty', fields.due_date)).toEqual({ field: 'due_date', op: 'empty' })
  expect(withOp({ field: 'due_date', op: 'empty' }, 'between', fields.due_date).values).toEqual(['today', 'today'])
  expect(withOp({ field: 'priority', op: 'in', values: [1, 2] }, 'not_in', fields.priority).values).toEqual([1, 2])
  expect([newCondition('assignee', fields.assignee), { field: 'assignee', op: 'empty' }, due, { field: '', op: '' }].map(c => isComplete(c))).toEqual([false, true, true, true])
})

test('an extra field is known in its project, with the conditions of its kind', () => {
  const id = '0198f3c1-0000-7000-8000-00000000000'
  const kinds = ['text', 'url', 'number', 'date', 'select', 'multi_select', 'checkbox', 'person'] as const
  const project = { fields: kinds.map((kind, i) => ({ id: id + i, kind, name: kind, options: [], position: i, required: false, archived_at: kind === 'url' ? '2027-03-01T00:00:00Z' : null })) } as unknown as ProjectBody
  const facts = kinds.map((_, i) => factsOf(`custom:${id}${i}`, project))
  expect(facts.map(f => f && opsOf(f).join(' '))).toEqual([
    'contains empty not_empty', undefined, 'on before after between empty not_empty', 'before not_before after on between empty not_empty', 'in not_in empty not_empty',
    'any_of all_of none_of empty not_empty', 'empty not_empty', 'in not_in empty not_empty',
  ])
  expect(factsOf(`custom:${id}0`)).toBeUndefined()
  const number = newCondition(`custom:${id}2`, facts[2]!)
  expect([number, { ...number, values: [0] }, { ...number, op: 'between', values: [1] }, { ...number, op: 'between', values: [null, 2] }, { ...number, op: 'between', values: [1, 2] }].map(c => isComplete(c, project))).toEqual([false, true, false, false, true])
  expect(newCondition(`custom:${id}6`, facts[6]!)).toEqual({ field: `custom:${id}6`, op: 'not_empty' })
})
