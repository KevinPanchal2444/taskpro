import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { complain, say } from '../../ui/messages'
import { keepTask } from '../tasks'

export function useRestore(workspace: string, id: string) {
  const client = useQueryClient()
  return useChange({
    mutationFn: () => ask('POST /workspaces/{workspace_id}/tasks/{id}/restore', { path: { workspace_id: workspace, id } }),
    onSuccess: now => {
      keepTask(client, workspace, now)
      liveOf(client, workspace).look()
      say(<FormattedMessage id="task.restored" values={{ key: now.key }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
}

/** Into the bin, with its subtasks. */
export function useRemove(workspace: string, { id, key }: TaskItem) {
  const client = useQueryClient()
  const restore = useRestore(workspace, id)
  return useChange({
    mutationFn: () => ask('DELETE /workspaces/{workspace_id}/tasks/{id}', { path: { workspace_id: workspace, id } }),
    onSuccess: ({ count }) => {
      void client.invalidateQueries({ queryKey: ['workspace', workspace, 'task', id] })
      liveOf(client, workspace).look()
      say(<FormattedMessage id="task.in_bin" values={{ key, count: count - 1 }} />, { name: <FormattedMessage id="action.undo" />, run: () => restore.mutate() })
    },
    onError: fault => complain(<FormattedMessage id="task.not_deleted" values={{ key, reason: <Reason fault={fault} changing /> }} />),
  })
}
