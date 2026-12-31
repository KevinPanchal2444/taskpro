import { useQueryClient } from '@tanstack/react-query'
import { ask } from '../../api/ask'
import type { LinkItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { useChange } from '../../api/useChange'
import { itemOf, keepTask } from '../tasks'

/** Links a task with another one. `kind` is how this one sees it. */
export function useLink(workspace: string, id: string) {
  const client = useQueryClient()
  return useChange({
    mutationFn: ({ kind, other }: { kind: LinkItem['kind']; other: string }) =>
      ask('POST /workspaces/{workspace_id}/tasks/{id}/links', { path: { workspace_id: workspace, id }, body: { kind, task_id: other } }),
    onSuccess: now => {
      keepTask(client, workspace, now)
      liveOf(client, workspace).show(itemOf(now), [], now.seq)
      liveOf(client, workspace).look() // the other end
    },
  })
}
