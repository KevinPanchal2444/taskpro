import { expect, test } from 'vitest'
import type { StatusItem, TaskItem } from '../../api/gen/types'
import { columnsOf, neighbours, withPlace, type Column } from './columns'

const status = (id: string) => ({ id }) as StatusItem
const task = (id: string) => ({ id }) as TaskItem
const column = (id: string, items: string, next: string | null = null): Column => ({ status: status(id), items: [...items].map(task), total: items.length, next })
const show = (columns: Column[]) => columns.map(c => `${c.status.id}:${c.items.map(t => t.id).join('')}:${c.total}`)

test('columns follow the project, and a new status has an empty one', () => {
  const data = { sections: [{ status: 'done', items: [task('x')], next: null, total: 7 }, { status: 'gone', items: [task('y')], next: null }], seq: 1, until: 0 }
  expect(show(columnsOf([status('new'), status('done')], data))).toEqual(['new::0', 'done:x:7'])
})

test('a task in the hand stands where it would land', () => {
  const columns = [column('new', 'abc'), column('done', 'xy')]
  expect(show(withPlace(columns, null))).toEqual(['new:abc:3', 'done:xy:2'])
  expect(show(withPlace(columns, { id: 'b', status: 'new', before: 'a' }))).toEqual(['new:bac:3', 'done:xy:2'])
  expect(show(withPlace(columns, { id: 'b', status: 'done', before: 'y' }))).toEqual(['new:ac:2', 'done:xby:3'])
  expect(show(withPlace(columns, { id: 'b', status: 'done' }))).toEqual(['new:ac:2', 'done:xyb:3'])
  expect(show(withPlace(columns, { id: 'gone', status: 'done' }))).toEqual(['new:abc:3', 'done:xy:2'])
})

test('neighbours are those without the task itself, and none at the end of what is not loaded whole', () => {
  const at = (c: Column, id: string, before?: string) => {
    const { above, below } = neighbours(c, id, before)
    return [above?.id, below?.id]
  }
  expect(at(column('new', 'abc'), 'b', 'a')).toEqual([undefined, 'a'])
  expect(at(column('new', 'abc'), 'a', 'c')).toEqual(['b', 'c'])
  expect(at(column('new', 'abc'), 'x')).toEqual(['c', undefined])
  expect(at(column('new', 'abc', 'more'), 'x')).toEqual([undefined, undefined])
  expect(at(column('new', ''), 'x')).toEqual([undefined, undefined])
})
