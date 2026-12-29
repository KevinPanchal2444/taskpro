import { expect, test } from 'vitest'
import type { TaskItem } from '../../api/gen/types'
import { byDay } from './days'

const task = (id: string, due_date: string | null, priority = 0) => ({ id, due_date, priority }) as TaskItem
const drawn = (tasks: TaskItem[], today: string, last: string) => byDay(tasks, today, last).map(g => `${g.name}: ${g.tasks.map(t => t.id).join(' ')}`)

test('overdue, today, the days of the coming week, later, without a day', () => {
  const tasks = [task('none', null), task('later', '2027-01-06'), task('week', '2027-01-05'), task('low', '2026-12-29', 1), task('high', '2026-12-29', 3), task('late', '2026-12-28'), task('old', '2025-01-01')]
  expect(drawn(tasks, '2026-12-29', '2027-01-05')).toEqual(['overdue: old late', '2026-12-29: high low', '2027-01-05: week', 'later: later', 'none: none'])
  expect(drawn(tasks, '2026-12-30', '2027-01-06')).toEqual(['overdue: old late high low', '2027-01-05: week', '2027-01-06: later', 'none: none'])
  expect(drawn([], '2026-12-29', '2027-01-05')).toEqual([])
})
