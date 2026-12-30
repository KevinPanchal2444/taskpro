import { expect, test } from 'vitest'
import type { ViewItem } from '../../api/gen/types'
import { keptOf, viewOf } from './kept'

const due = { field: 'due_date', op: 'before', values: ['today+7'] }
const shown = { layout: 'list', filter: [due], sort: '-priority,due_date', columns: 'key,title' } as const
const saved = (project: string | null, what: ReturnType<typeof viewOf>): ViewItem => ({ id: 'v', name: 'V', owner_id: 'a', shared: false, project_id: project, ...what })

test('a view gives back the page from which it was saved', () => {
  for (const project of ['p', null]) {
    expect(keptOf(saved(project, viewOf(project ?? undefined, { ...shown, filter: [due] })))).toEqual({ ...shown, finished: undefined })
    expect(keptOf(saved(project, viewOf(project ?? undefined, { finished: 'all' })))).toEqual({ finished: 'all' })
  }
  expect(viewOf('p', { filter: [due] }).query.filter).toEqual([{ field: 'project', op: 'in', values: ['p'] }, due])
  // Across projects the condition for a project is one like the others.
  const some = { field: 'project', op: 'in', values: ['p'] }
  expect(keptOf(saved(null, viewOf(undefined, { filter: [some] }))).filter).toEqual([some])
})
