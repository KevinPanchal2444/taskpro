import type { ViewItem, ViewQuery } from '../../api/gen/types'
import { readColumns, writeColumns, type Column } from '../list'
// Not through its index.ts, because the parts of a task are large.
// eslint-disable-next-line no-restricted-imports
import { readSort, writeSort, type Kept } from '../tasks/address'

/** What the page of a view begins with. Its project is a part of the page, so its condition is left out. */
export function keptOf({ layout, project_id, query }: ViewItem): Kept {
  const own = project_id ? query.filter.findIndex(c => c.field === 'project' && c.op === 'in' && c.values?.length === 1 && c.values[0] === project_id) : -1
  const filter = own < 0 ? query.filter : query.filter.toSpliced(own, 1)
  return {
    layout: layout === 'board' ? undefined : layout,
    finished: query.finished ? 'all' : undefined,
    filter: filter.length ? filter : undefined,
    sort: writeSort(query.sort),
    columns: query.columns.length ? writeColumns(query.columns as Column[]) : undefined,
  }
}

/** What the server keeps of a page. */
export const viewOf = (project: string | undefined, { layout, finished, filter = [], sort, columns }: Kept): { layout: ViewItem['layout']; query: ViewQuery } => ({
  layout: layout ?? 'board',
  query: {
    filter: [...(project ? [{ field: 'project', op: 'in', values: [project] }] : []), ...filter],
    sort: readSort(sort),
    columns: columns ? readColumns(columns) : [],
    ...(finished && { finished: true }),
  },
})
