import type { Condition, StatusItem, TaskItem } from '../../api/gen/types'
import type { Asked, Tasks } from '../../api/live/lists'

/** In a calendar the status is a day. */
export type Column<Status extends { id: string } = StatusItem> = { status: Status; items: TaskItem[]; total: number; next: string | null }
/** Where a task would land: in this column, above that task or at its end. */
export type Place = { id: string; status: string; before?: string }

/** Finished tasks stay for so many days, today included, unless somebody wants all of them. */
export const recentDays = 14

export const askBoard = (project: string, isAll: boolean, filter: Condition[] = []): Asked => ({
  board: project,
  filter: isAll ? filter : [...filter, { field: 'completed_at', op: 'not_before', values: [`today-${recentDays - 1}`] }],
})

/** The columns in the order of the project. A status that was added a moment ago has none in the answer yet. */
export const columnsOf = (statuses: StatusItem[], { sections }: Tasks): Column[] =>
  statuses.map(status => {
    const { items = [], total = 0, next = null } = sections.find(s => s.status === status.id) ?? {}
    return { status, items, total, next }
  })

/** The same columns with the task that is in the hand where it would land. */
export function withPlace<Status extends { id: string }>(columns: Column<Status>[], place: Place | null): Column<Status>[] {
  const held = place && columns.flatMap(c => c.items).find(t => t.id === place.id)
  if (!held) return columns
  return columns.map(c => {
    const has = c.items.includes(held)
    if (!has && c.status.id !== place.status) return c
    const others = c.items.filter(t => t !== held)
    if (c.status.id !== place.status) return { ...c, items: others, total: c.total - 1 }
    const at = others.findIndex(t => t.id === place.before)
    return { ...c, items: others.toSpliced(at < 0 ? others.length : at, 0, held), total: has ? c.total : c.total + 1 }
  })
}

/** The tasks above and below a place. At the end of a column that is not loaded whole there are none, which means its real end. */
export function neighbours({ items, next }: Column, id: string, before?: string) {
  const others = items.filter(t => t.id !== id)
  const at = others.findIndex(t => t.id === before)
  if (at < 0) return next ? {} : { above: others.at(-1) }
  return { above: others[at - 1], below: others[at] }
}
