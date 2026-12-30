import type { Condition } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
// Not through its index.ts, because every page of a project asks this before its parts are loaded.
// eslint-disable-next-line no-restricted-imports
import { addDays, nextMonday } from '../tasks/dates'

/** The days of the month or the week with this day, in whole weeks. A week begins on Monday, as in a filter. */
export function daysOf(day: string, span?: 'week') {
  const monday = (of: string) => addDays(nextMonday(of), -7)
  const first = monday(span ? day : `${day.slice(0, 8)}01`)
  const end = span ? addDays(first, 7) : nextMonday(addDays(stepFrom(day, 1), -1))
  const days: string[] = []
  for (let at = first; at !== end; at = addDays(at, 1)) days.push(at)
  return days
}

/** The first day of the month before or after, or the same weekday of the week before or after. */
export function stepFrom(day: string, step: 1 | -1, span?: 'week') {
  if (span) return addDays(day, 7 * step)
  const first = `${day.slice(0, 8)}01`
  return step > 0 ? `${addDays(first, 31).slice(0, 8)}01` : `${addDays(first, -1).slice(0, 8)}01`
}

type Of = { filter?: Condition[]; day?: string; span?: 'week' }

/** What is due on these days, and what is still to be done and has no date. */
export function askCalendar(project: string | undefined, { filter = [], day, span }: Of, today: string): { dated: Asked; undated: Asked } {
  const days = daysOf(day ?? today, span)
  const all = project ? [...filter, { field: 'project', op: 'in', values: [project] }] : filter
  return {
    dated: { filter: [...all, { field: 'due_date', op: 'between', values: [days[0]!, days.at(-1)!] }], sort: [{ field: 'due_date', direction: 'asc' }, { field: 'priority', direction: 'desc' }] },
    undated: {
      filter: [...all, { field: 'due_date', op: 'empty' }, { field: 'status_category', op: 'not_in', values: ['done', 'cancelled'] }],
      sort: [{ field: 'priority', direction: 'desc' }],
      counts: true,
    },
  }
}
