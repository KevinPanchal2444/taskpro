import '../../i18n/settings'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/fields'
import { say } from '../../ui/messages'

export function Delete({ workspace: { id, name }, open, onClose }: { workspace: WorkspaceBody; open: boolean; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const navigate = useNavigate()
  const form = useFields({ name: '' })
  // Unlike in other dialogs nothing typed is kept, or the next time one press would delete the workspace.
  const close = () => {
    form.reset()
    onClose()
  }
  const remove = useChange({
    mutationFn: (body: { name: string }) => ask('DELETE /workspaces/{workspace_id}', { path: { workspace_id: id }, body }),
    onSuccess: async () => {
      close()
      await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      await navigate({ to: '/' })
      client.removeQueries({ queryKey: queries.workspace(id).queryKey })
      say(<FormattedMessage id="workspace.deleted" values={{ name }} />)
    },
  })
  return (
    <Dialog title={<FormattedMessage id="workspace.delete.title" values={{ name }} />} open={open} onClose={close}>
      <Form
        form={form}
        onSend={remove.mutateAsync}
        kind="delete"
        action={<FormattedMessage id="workspace.delete" />}
        onCancel={close}
        cancel={<FormattedMessage id="workspace.keep" />}
      >
        <p className="mt-3">
          <FormattedMessage id="workspace.delete.text" />
        </p>
        <TextField
          label={formatMessage({ id: 'workspace.delete.name' })}
          autoComplete="off"
          {...fieldOf(form, 'name', formatMessage({ id: 'workspace.delete.missing' }))}
        />
      </Form>
    </Dialog>
  )
}
