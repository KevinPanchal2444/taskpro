import { expect, test } from 'vitest'
import { moveTask, type Task } from './tasks'

const all = ['a todo', 'b todo', 'c doing', 'd doing'].map(text => {
  const [key, status] = text.split(' ')
  return { key, status } as Task
})
const text = (tasks: Task[]) => tasks.map(t => `${t.key} ${t.status}`).join(', ')

test('a task moves before another one, or to the end', () => {
  expect(text(moveTask(all, 'a', 'doing', 'd'))).toBe('b todo, c doing, a doing, d doing')
  expect(text(moveTask(all, 'a', 'done'))).toBe('b todo, c doing, d doing, a done')
  expect(text(moveTask(all, 'd', 'doing', 'c'))).toBe('a todo, b todo, d doing, c doing')
})

test('a move that makes no sense changes nothing', () => {
  expect(moveTask(all, 'a', 'todo', 'a')).toBe(all)
  expect(moveTask(all, 'x', 'todo')).toBe(all)
})
