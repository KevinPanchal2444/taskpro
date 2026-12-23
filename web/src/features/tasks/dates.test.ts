import { expect, test } from 'vitest'
import type { Task } from '../../demo/tasks'
import { addDays, daysBetween, dueText, nextMonday } from './dates'
import { groupByDue } from './groups'

const now = '2026-12-23' // a Wednesday

test('a due date is written as people say it', () => {
  const texts = ['2026-12-18', '2026-12-22', '2026-12-23', '2026-12-24', '2026-12-28', '2027-01-08'].map(day => dueText(day, now))
  expect(texts).toEqual(['18 Dec, 5 days late', '22 Dec, 1 day late', 'Today', 'Tomorrow', '28 Dec', '8 Jan 2027'])
})

test('days are counted across the end of a year and across the change of the clocks', () => {
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
  expect(daysBetween('2026-03-28', '2026-03-30')).toBe(2)
  expect(daysBetween('2026-10-24', '2026-10-26')).toBe(2)
})

test('next Monday is never today', () => {
  expect(['2026-12-21', '2026-12-23', '2026-12-27'].map(nextMonday)).toEqual(['2026-12-28', '2026-12-28', '2026-12-28'])
})

test('my work is sorted into overdue, the days of a week, later and no date', () => {
  const dues = [null, '2027-01-08', '2026-12-30', '2026-12-23', '2026-12-21', '2026-12-18', '2026-12-23', '2026-12-31']
  const tasks = dues.map((due, at) => ({ key: `OPS-${at}`, due }) as Task)
  const groups = groupByDue(tasks, now).map(g => [g.day ?? g.name, ...g.tasks.map(t => t.key)])
  expect(groups).toEqual([
    ['overdue', 'OPS-5', 'OPS-4'],
    ['2026-12-23', 'OPS-3', 'OPS-6'],
    ['2026-12-30', 'OPS-2'],
    ['later', 'OPS-7', 'OPS-1'],
    ['none', 'OPS-0'],
  ])
  expect(groupByDue([], now)).toEqual([])
})
