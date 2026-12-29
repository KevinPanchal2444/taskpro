import { expect, test } from 'vitest'
import { readShown, readSort, sortBy } from './address'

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
