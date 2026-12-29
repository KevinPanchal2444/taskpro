import type { Condition, Sort } from '../../api/gen/types'

/** What the address of a project says about its tasks, so that a link shows a colleague the same thing. */
export type Shown = {
  layout?: 'list'
  /** Key of the open task. */
  task?: string
  /** On the board: also what was finished long ago. */
  finished?: 'all'
  filter?: Condition[]
  /** Such as "-priority,due_date": the highest priority first, and among those what is due first. */
  sort?: string
  /** Such as "key,title,labels". */
  columns?: string
}

const text = (value: unknown) => (typeof value === 'string' && value ? value : undefined)
const isCondition = (c: unknown): c is Condition => typeof c === 'object' && c !== null && 'field' in c && typeof c.field === 'string' && 'op' in c && typeof c.op === 'string' && (!('values' in c) || c.values === null || Array.isArray(c.values))
/** What is no condition stays as one that the server refuses. Without it one would see more tasks than the sender of the link. */
const readFilter = (filter: unknown): Condition[] => (Array.isArray(filter) ? filter : [filter]).map(c => (!isCondition(c) ? { field: '', op: '' } : c.values === null ? { field: c.field, op: c.op } : c))

/** Leaves out what makes no sense, but not in a filter. */
export const readShown = (search: Record<string, unknown>): Shown => ({
  layout: search.layout === 'list' ? 'list' : undefined,
  task: text(search.task),
  finished: search.finished === 'all' ? 'all' : undefined,
  filter: search.filter === undefined || (Array.isArray(search.filter) && !search.filter.length) ? undefined : readFilter(search.filter),
  sort: text(search.sort),
  columns: text(search.columns),
})

export type SortField = 'key' | 'priority' | 'start_date' | 'due_date' | 'created_at' | 'updated_at'
/** What one wants to see first after one press. */
const firstWay: Record<SortField, Sort['direction']> = { key: 'asc', priority: 'desc', start_date: 'asc', due_date: 'asc', created_at: 'desc', updated_at: 'desc' }
export const isSortField = (name: string): name is SortField => name in firstWay

const mostLevels = 3

export const readSort = (sort = ''): Sort[] =>
  sort
    .split(',')
    .map(part => ({ field: part.replace(/^-/, ''), direction: part.startsWith('-') ? ('desc' as const) : ('asc' as const) }))
    .filter(({ field }, i, all) => isSortField(field) && all.findIndex(other => other.field === field) === i)
    .slice(0, mostLevels) as Sort[]

const written = (sort: Sort[]) => sort.map(s => (s.direction === 'desc' ? `-${s.field}` : s.field)).join(',') || undefined

/** After a press on the head of a column: this way, then the other way, then not any more. `isNext` adds a second level. */
export function sortBy(field: SortField, sort: Sort[], isNext: boolean) {
  const first = firstWay[field]
  const old = sort.find(s => s.field === field)
  const now: Sort[] = !old ? [{ field, direction: first }] : old.direction === first ? [{ field, direction: first === 'asc' ? 'desc' : 'asc' }] : []
  if (!isNext) return written(now)
  return written(old ? sort.flatMap(s => (s === old ? now : [s])) : [...sort.slice(0, mostLevels - 1), ...now])
}
