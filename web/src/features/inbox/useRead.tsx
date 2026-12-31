import { useQueryClient } from '@tanstack/react-query'
import { ask } from '../../api/ask'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { complain } from '../../ui/messages'

/** Marks a part of the inbox as read, or takes that back. The other devices of the same person hear of it. */
export function useRead(workspace: string) {
  const client = useQueryClient()
  return useChange({
    mutationFn: (body: { ids: string[] } | { all: true } | { undo: string }) => ask('POST /workspaces/{workspace_id}/notifications/read', { path: { workspace_id: workspace }, body }),
    onSuccess: () => liveOf(client, workspace).look(),
    onError: fault => complain(<Reason fault={fault} changing />),
  })
}
