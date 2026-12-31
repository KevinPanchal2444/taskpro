import { useSuspenseQuery, type QueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { TaskBody, TaskItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { isGone } from '../../api/request'
import { createStore } from '../../ui/store'

/** What this person has changed and the server has not answered yet. Lists have it already, see `Live.show`. */
export const underWay = createStore<ReadonlyMap<string, Partial<TaskItem>>>(new Map())

/** What a list holds of a task that was loaded whole. */
export function itemOf(task: TaskBody): TaskItem {
  const item: Partial<TaskBody> = { ...task }
  for (const more of ['description', 'subtasks', 'links', 'watcher_ids', 'seq'] as const) delete item[more]
  return item as TaskItem
}

/** A whole task with its text and its subtasks, as this person has it. Whoever loses it while it is open sees it no longer. */
export function useTask(workspace: string, id: string): TaskBody {
  const { data, error } = useSuspenseQuery(queries.task(workspace, id))
  if (isGone(error)) throw error
  const changes = underWay.use()
  return useMemo(() => ({ ...data, ...changes.get(id), subtasks: data.subtasks.map(s => ({ ...s, ...changes.get(s.id) })) }), [data, changes, id])
}

/** Puts the answer of the server wherever this task is loaded whole, also as a subtask. */
export function keepTask(client: QueryClient, workspace: string, now: TaskBody) {
  const isWhole = { queryKey: ['workspace', workspace, 'task'], predicate: (q: { queryKey: readonly unknown[] }) => q.queryKey.length === 4 }
  client.setQueriesData<TaskBody>(isWhole, old => {
    if (!old) return old
    if (old.id === now.id) return now
    if (!old.subtasks.some(s => s.id === now.id && s.version <= now.version)) return old
    return { ...old, subtasks: old.subtasks.map(s => (s.id === now.id ? itemOf(now) : s)) }
  })
}
