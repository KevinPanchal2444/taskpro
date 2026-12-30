import { expect, test } from 'vitest'
import { changesOf, readChanged, readShown, readSort, sortBy, withChanges } from './address'

test('an address with nonsense shows what is left of it', () => {
  expect(readShown({ layout: 'circle', task: 7, filter: [], sort: '', finished: 'some' })).toEqual({})
  // A broken filter is not left out, because the page would then show more than whoever sent the link saw.
  const broken = { field: '', op: '' }
  expect(readShown({ filter: 'x' })).toEqual({ filter: [broken] })
  expect(readShown({ layout: 'list', filter: [{ field: 'priority', op: 'in', values: [4] }, 5] }).filter).toEqual([{ field: 'priority', op: 'in', values: [4] }, broken])
  expect(readShown({ filter: [{ field: 'text', op: 'contains', values: ['a'] }] }).filter).toHaveLength(1)
  expect(readSort('-priority,nonsense,due_date,priority,key,created_at')).toEqual([
    { field: 'priority', direction: 'desc' },
    { field: 'due_date', direction: 'asc' },
    { field: 'key', direction: 'asc' },
  ])
  expect(readSort()).toEqual([])
})

test('a head sorts one way, then the other way, then not any more', () => {
  const press = (sort: string | undefined, field: 'priority' | 'due_date' | 'key' | 'created_at', isNext = false) => sortBy(field, readSort(sort), isNext)
  expect(press(undefined, 'priority')).toBe('-priority')
  expect(press('-priority', 'priority')).toBe('priority')
  expect(press('priority', 'priority')).toBeUndefined()
  expect(press('-priority', 'due_date')).toBe('due_date')
  expect(press('-priority', 'due_date', true)).toBe('-priority,due_date')
  expect(press('-priority,due_date', 'priority', true)).toBe('priority,due_date')
  expect(press('priority,due_date', 'priority', true)).toBe('due_date')
  expect(press('-priority,due_date,key', 'created_at', true)).toBe('-priority,due_date,-created_at')
})

test('the address of a view says only where it differs, also that something is gone', () => {
  const due = { field: 'due_date', op: 'before', values: ['today+7'] }
  const base = { layout: 'list' as const, filter: [due], sort: 'due_date' }
  expect(changesOf(base, { sort: 'due_date', filter: [due] })).toEqual({ sort: undefined, filter: undefined })
  const gone = changesOf(base, { sort: undefined, filter: undefined, layout: undefined, task: 'OPS-1' })
  expect(gone).toEqual({ sort: '', filter: [], layout: '', task: 'OPS-1' })
  expect(withChanges(base, readChanged(gone))).toEqual({ task: 'OPS-1' })
  expect(withChanges(base, { sort: '-priority' })).toEqual({ ...base, sort: '-priority', task: undefined })
  expect(changesOf({}, { sort: undefined })).toEqual({ sort: undefined })
})
