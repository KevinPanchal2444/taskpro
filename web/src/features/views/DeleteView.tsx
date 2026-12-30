import '../../i18n/lists'
import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { Form, useFields } from '../../api/Form'
import type { ViewItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'
import { keepFocus } from '../../ui/useKeptFocus'

type Props = { workspace: WorkspaceBody; view: ViewItem; open: boolean; onClose: () => void; onDeleted?: () => Promise<void> }

/** It asks, because links to a deleted view lead nowhere, also if somebody makes the same one again. */
export function DeleteView({ workspace, view, open, onClose, onDeleted }: Props) {
  const client = useQueryClient()
  const form = useFields({})
  const send = async () => {
    await ask('DELETE /workspaces/{workspace_id}/views/{id}', { path: { workspace_id: workspace.id, id: view.id } })
    onClose()
    await onDeleted?.()
    client.setQueryData(queries.views(workspace.id).queryKey, old => old?.filter(v => v.id !== view.id))
    keepFocus('main')
    say(<FormattedMessage id="view.deleted" values={{ name: view.name }} />)
  }
  return (
    <Dialog title={<FormattedMessage id="view.delete.title" values={{ name: view.name }} />} open={open} onClose={onClose}>
      <Form form={form} onSend={send} onCancel={onClose} kind="delete" action={<FormattedMessage id="view.delete" />}>
        <p className="mt-3">
          <FormattedMessage id={view.shared ? 'view.delete.shared' : 'view.delete.text'} />
        </p>
      </Form>
    </Dialog>
  )
}
