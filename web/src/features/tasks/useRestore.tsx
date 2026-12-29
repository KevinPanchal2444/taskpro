import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { complain, say } from '../../ui/messages'
import { keepTask } from './useTask'

/** Out of the bin, with the subtasks that went into it together with the task. */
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
