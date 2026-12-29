import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { allFields, isComplete, newCondition, opsOf, withOp } from './fields'

test('the fields and their conditions are those of the server', () => {
  const source = readFileSync('../server/internal/filter/filter.go', 'utf8')
  const table = /var fields = map\[string\]field\{\n(.*?)\n\}/s.exec(source)![1]!
  const rows = [...table.matchAll(/"(\w+)":\s+\{(\w+), "[^"]*", (true|false)\}/g)].map(([, name, kind, empty]) => [name!, kind!, empty === 'true'] as const)
  expect(allFields.toSorted()).toEqual(rows.map(([name]) => name).filter(name => name !== 'project').toSorted())
  const ops: Record<string, string> = { labels: 'any_of all_of none_of', days: 'before not_before after on between', moments: 'before not_before after between', text: 'contains' }
  for (const [name, kind, mayBeEmpty] of rows)
    if (name !== 'project') expect(opsOf(name as 'status').join(' '), name).toBe(`${ops[kind] ?? 'in not_in'}${mayBeEmpty ? ' empty not_empty' : ''}`)
})

test('another word for how keeps the values that make sense there', () => {
  const due = newCondition('due_date')
  expect(due).toEqual({ field: 'due_date', op: 'before', values: ['today'] })
  const between = withOp({ ...due, values: ['today+7'] }, 'between')
  expect(between.values).toEqual(['today+7', 'today+7'])
  expect(withOp({ ...between, values: ['today', 'today+7'] }, 'on').values).toEqual(['today'])
  expect(withOp(between, 'empty')).toEqual({ field: 'due_date', op: 'empty' })
  expect(withOp({ field: 'due_date', op: 'empty' }, 'between').values).toEqual(['today', 'today'])
  expect(withOp({ field: 'priority', op: 'in', values: [1, 2] }, 'not_in').values).toEqual([1, 2])
  expect([newCondition('assignee'), { field: 'assignee', op: 'empty' }, due, { field: '', op: '' }].map(isComplete)).toEqual([false, true, true, true])
})
