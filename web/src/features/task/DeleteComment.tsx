import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'

type Props = { workspace: string; task: string; comment: string; open: boolean; onClose: () => void }

/** It asks, because a deleted comment leaves nothing from which it could come back. */
export function DeleteComment({ workspace, task, comment, open, onClose }: Props) {
  const client = useQueryClient()
  const form = useFields({})
  const send = async () => {
    await ask('DELETE /workspaces/{workspace_id}/comments/{id}', { path: { workspace_id: workspace, id: comment } })
    onClose()
    client.setQueryData(queries.comments(workspace, task).queryKey, old => old?.filter(c => c.id !== comment))
    say(<FormattedMessage id="comment.deleted" />)
  }
  return (
    <Dialog title={<FormattedMessage id="comment.delete.title" />} open={open} onClose={onClose}>
      <Form form={form} onSend={send} onCancel={onClose} kind="delete" action={<FormattedMessage id="comment.delete" />}>
        <p className="mt-3">
          <FormattedMessage id="comment.delete.text" />
        </p>
      </Form>
    </Dialog>
  )
}
