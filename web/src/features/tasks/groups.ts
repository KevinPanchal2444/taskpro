import type { Task } from '../../demo/tasks'
import { addDays } from './dates'

export type Group = { name: 'overdue' | 'day' | 'later' | 'none'; day?: string; tasks: Task[] }

/** My work: overdue, each day of the next seven that has something, later, no date. */
export function groupByDue(tasks: Task[], now: string): Group[] {
  const week = addDays(now, 7)
  const dated = tasks.filter(t => t.due !== null).sort((a, b) => a.due!.localeCompare(b.due!))
  const days = [...new Set(dated.map(t => t.due!))].filter(day => day >= now && day <= week)
  const groups: Group[] = [
    { name: 'overdue', tasks: dated.filter(t => t.due! < now) },
    ...days.map(day => ({ name: 'day' as const, day, tasks: dated.filter(t => t.due === day) })),
    { name: 'later', tasks: dated.filter(t => t.due! > week) },
    { name: 'none', tasks: tasks.filter(t => t.due === null) },
  ]
  return groups.filter(g => g.tasks.length > 0)
}
