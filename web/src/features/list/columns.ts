import type { Condition, ProjectBody, UsedField } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
import type { MenuField } from '../tasks'
// Not through its index.ts, because every page knows what an address asks for, and the parts of a task are large.
// eslint-disable-next-line no-restricted-imports
import { readSort, type SortField } from '../tasks/address'
// eslint-disable-next-line no-restricted-imports
import { canSort, extraName, extraOf, extrasOf, isExtra, type ExtraName } from '../tasks/extra'

type ColumnFacts = { width: string; sort?: SortField; field?: MenuField; extra?: UsedField }
/** In the order in which they stand. The title takes what is left. */
export const columns = {
  key: { width: '6.5rem', sort: 'key' },
  title: { width: 'minmax(11.75rem, 1fr)' }, // so that the usual columns and the boxes fit into a window of 1280 px
  status: { width: '10rem', field: 'status_id' },
  priority: { width: '7rem', field: 'priority', sort: 'priority' },
  assignee: { width: '11rem', field: 'assignee_id' },
  labels: { width: '14rem', field: 'label_ids' },
  type: { width: '8rem', field: 'type_id' },
  start_date: { width: '8.5rem', field: 'start_date', sort: 'start_date' },
  due_date: { width: '11rem', field: 'due_date', sort: 'due_date' },
  created_at: { width: '8.5rem', sort: 'created_at' },
  updated_at: { width: '8.5rem', sort: 'updated_at' },
} satisfies Record<string, ColumnFacts>
type OwnColumn = keyof typeof columns
/** `mark` is there while one chooses several tasks. */
export type Column = OwnColumn | ExtraName | 'mark'
export function factsOf(column: Column, project?: ProjectBody): ColumnFacts {
  if (column === 'mark') return { width: '1.75rem' }
  if (!isExtra(column)) return columns[column]
  const extra = extraOf(project, column)
  return { width: extra?.kind === 'text' || extra?.kind === 'url' || extra?.kind === 'multi_select' ? '14rem' : '9rem', extra, ...(extra && canSort(extra) && { sort: column }) }
}

const ownColumns = Object.keys(columns) as OwnColumn[]
/** All that a project can show. Across projects there are no extra fields. */
export const columnsFor = (project?: ProjectBody): Column[] => [...ownColumns, ...extrasOf(project).map(f => extraName(f.id))]
const standard = 'key,title,status,priority,assignee,due_date'

/** Those that the address names. A list without titles would say nothing, so the title is always there. */
export function readColumns(text = standard): Column[] {
  const wanted = text.split(',')
  return [...ownColumns.filter(c => c === 'title' || wanted.includes(c)), ...new Set(wanted.filter(isExtra))]
}
export function writeColumns(chosen: Column[]) {
  const text = readColumns(chosen.join(',')).join(',')
  return text === standard ? undefined : text
}

/** The conditions of the address come first, so that the server and the address count them alike. Without a project it goes across all. */
export const askList = (project: string | undefined, { filter = [], sort }: { filter?: Condition[]; sort?: string }): Asked => ({
  filter: project ? [...filter, { field: 'project', op: 'in', values: [project] }] : filter,
  sort: readSort(sort),
  counts: true,
})
