import { expect, test } from 'vitest'
import type { Event } from '../../api/gen/types'
import { entriesOf, whoChanged } from './history'

let seq = 0
const event = (minute: number, actor_id: string, kind: string, data: object = {}) =>
  ({ seq: ++seq, at: `2027-03-08T09:${String(minute).padStart(2, '0')}:00Z`, actor_id, kind, data }) as Event
const changed = (minute: number, who: string, changes: object, more: object = {}) => event(minute, who, 'task.updated', { changes, ...more })
const short = (events: Event[]) => entriesOf(events).map(e => [e.at.slice(14, 16), e.who, e.kind, e.changes, ...(e.isTextChanged ? ['text'] : [])])

test('quick changes by one person are one entry, from the first value to the last', () => {
  const events = [
    event(0, 'ann', 'task.created'),
    changed(1, 'ann', { priority: [0, 2] }),
    changed(5, 'ann', { priority: [2, 3], due_date: [null, '2027-03-09'] }),
    changed(9, 'ann', {}, { description_changed: true }),
    changed(15, 'ann', { priority: [3, 4] }), // six minutes later
    changed(16, 'bob', { priority: [4, 0] }),
  ]
  expect(short(events)).toEqual([
    ['00', 'ann', 'created', {}],
    ['09', 'ann', 'changed', { priority: [0, 3], due_date: [null, '2027-03-09'] }, 'text'],
    ['15', 'ann', 'changed', { priority: [3, 4] }],
    ['16', 'bob', 'changed', { priority: [4, 0] }],
  ])
})

test('what was changed and changed back, and the place on the board, are not worth a line', () => {
  expect(short([changed(1, 'ann', { priority: [0, 2] }), changed(2, 'ann', { priority: [2, 0] }), changed(3, 'bob', { rank: ['a', 'b'] })])).toEqual([])
  expect(short([changed(1, 'ann', { label_ids: [['x'], ['x', 'y']] }), changed(2, 'ann', { label_ids: [['x', 'y'], ['x']] })])).toEqual([])
})

test('a comment or the bin between two changes divides them', () => {
  const events = [changed(1, 'ann', { priority: [0, 1] }), event(2, 'ann', 'comment.created'), changed(3, 'ann', { priority: [1, 2] }), event(4, 'ann', 'task.deleted'), event(5, 'ann', 'task.restored')]
  expect(short(events).map(e => e.slice(0, 3))).toEqual([
    ['01', 'ann', 'changed'],
    ['03', 'ann', 'changed'],
    ['04', 'ann', 'deleted'],
    ['05', 'ann', 'restored'],
  ])
})

test('who changed a field last', () => {
  const events = [changed(1, 'ann', { priority: [0, 1] }), changed(2, 'bob', {}, { description_changed: true }), changed(3, 'cem', { title: ['a', 'b'] })]
  expect(whoChanged(events, 'priority')?.actor_id).toBe('ann')
  expect(whoChanged(events, 'description')?.actor_id).toBe('bob')
  expect(whoChanged(events, 'due_date')).toBeUndefined()
})

test('a link stands between the changes, with the key of the other task', () => {
  const entries = entriesOf([changed(1, 'ann', { priority: [0, 2] }), event(2, 'ann', 'task.linked', { kind: 'blocked_by', other_task_id: 'x', other_key: 'OPS-7' }), changed(3, 'ann', { priority: [2, 3] })])
  expect(entries.map(e => [e.kind, e.link])).toEqual([['changed', undefined], ['linked', { kind: 'blocked_by', key: 'OPS-7' }], ['changed', undefined]])
})
