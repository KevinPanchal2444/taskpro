import { useMutation, useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProfileWorkspace } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'

export function Leave({ workspace, open, onClose }: { workspace: ProfileWorkspace; open: boolean; onClose: () => void }) {
  const client = useQueryClient()
  const name = workspace.name
  const leave = useMutation({
    mutationFn: (id: string) => ask('POST /workspaces/{workspace_id}/leave', { path: { workspace_id: id } }),
    onSuccess: async (_, id) => {
      client.removeQueries({ queryKey: queries.workspace(id).queryKey })
      await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      say(<FormattedMessage id="workspace.left" values={{ name }} />)
    },
    onSettled: onClose,
  })
  return (
    <Dialog
      title={<FormattedMessage id="workspace.leave.title" values={{ name }} />}
      open={open}
      onClose={onClose}
      returnTo={() => document.querySelector<HTMLElement>('main')}
    >
      <p className="mt-3">
        <FormattedMessage id="workspace.leave.text" />
      </p>
      <div className={endsClass}>
        <Button onClick={onClose}>
          <FormattedMessage id="workspace.stay" />
        </Button>
        <Button kind="delete" working={leave.isPending} onClick={() => leave.mutate(workspace.id)}>
          <FormattedMessage id="workspace.leave" />
        </Button>
      </div>
    </Dialog>
  )
}
