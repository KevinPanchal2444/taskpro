import { useQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { queries } from '../../api/queries'

/** The projects of the tasks, with their statuses and what one may do there. */
export function useProjectsOf(workspace: string, project: ProjectBody | undefined, items: TaskItem[]) {
  const ids = useMemo(() => (project ? [] : [...new Set(items.map(t => t.project_id))]), [project, items])
  const loaded = useQueries({ queries: ids.map(id => queries.project(workspace, id)), combine: all => all.flatMap(({ data }) => data ?? []) })
  return useMemo(() => new Map((project ? [project] : loaded).map(p => [p.id, p])), [project, loaded])
}
