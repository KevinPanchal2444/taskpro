import type { TaskItem } from '../../api/gen/types'

/** "overdue", a day of the coming week such as 2026-12-29, "later" or "none". */
export type Group = { name: string; tasks: TaskItem[] }

/** The tasks by the day on which they are due: what comes first is first, and on each day the most urgent. After `last` comes "later". */
export function byDay(tasks: TaskItem[], today: string, last: string): Group[] {
  const nameOf = ({ due_date: due }: TaskItem) => (!due ? 'none' : due < today ? 'overdue' : due > last ? 'later' : due)
  const place = (t: TaskItem) => t.due_date ?? '9999'
  const groups: Group[] = []
  for (const task of tasks.toSorted((a, b) => place(a).localeCompare(place(b)) || b.priority - a.priority || a.id.localeCompare(b.id))) {
    const name = nameOf(task)
    if (groups.at(-1)?.name !== name) groups.push({ name, tasks: [] })
    groups.at(-1)!.tasks.push(task)
  }
  return groups
}
