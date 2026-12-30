import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../../api/ask'
import { Form, useFields } from '../../../api/Form'
import type { FileItem } from '../../../api/gen/types'
import { queries } from '../../../api/queries'
import { Dialog } from '../../../ui/Dialog'
import { say } from '../../../ui/messages'

type Props = { workspace: string; task: string; file: FileItem; open: boolean; onClose: () => void; returnTo: () => HTMLElement | null }

/** It asks, because nobody can bring a file back on this page. */
export function DeleteFile({ workspace, task, file, open, onClose, returnTo }: Props) {
  const client = useQueryClient()
  const form = useFields({})
  const send = async () => {
    await ask('DELETE /workspaces/{workspace_id}/files/{id}', { path: { workspace_id: workspace, id: file.id } })
    onClose()
    client.setQueryData(queries.task(workspace, task).queryKey, old => old && { ...old, files: old.files.filter(f => f.id !== file.id) })
    say(<FormattedMessage id="file.deleted" values={{ name: file.name }} />)
  }
  return (
    <Dialog title={<FormattedMessage id="file.delete.title" values={{ name: file.name }} />} open={open} onClose={onClose} returnTo={returnTo}>
      <Form form={form} onSend={send} onCancel={onClose} kind="delete" action={<FormattedMessage id="file.delete" />}>
        <p className="mt-3">
          <FormattedMessage id="file.delete.text" />
        </p>
      </Form>
    </Dialog>
  )
}
