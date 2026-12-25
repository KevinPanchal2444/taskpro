import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ProjectBody, StatusItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { SelectField } from '../../ui/fields'
import { say } from '../../ui/messages'

type Props = { workspace: WorkspaceBody; project: ProjectBody; status: StatusItem; open: boolean; onClose: () => void }

export function DeleteStatus({ status, open, onClose, ...rest }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-status="${status.id}"]`) ?? document.querySelector<HTMLElement>('main')
  return (
    <Dialog title={<FormattedMessage id="status.delete.title" values={{ name: status.name }} />} open={open} onClose={onClose} returnTo={back}>
      <Fields status={status} onClose={onClose} {...rest} />
    </Dialog>
  )
}

/** Only the server knows whether tasks have this status, those in the bin included. It says so at the field. */
function Fields({ workspace, project, status, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const form = useFields({ move_to: '' })
  const remove = useChange({
    mutationFn: ({ move_to }: { move_to: string }) =>
      ask('DELETE /workspaces/{workspace_id}/statuses/{id}', { path: { workspace_id: workspace.id, id: status.id }, query: move_to ? { move_to } : {} }),
    onSuccess: async () => {
      onClose()
      await client.invalidateQueries({ queryKey: queries.project(workspace.id, project.id).queryKey })
      say(<FormattedMessage id="status.deleted" values={{ name: status.name }} />)
    },
  })
  return (
    <Form form={form} onSend={remove.mutateAsync} kind="delete" action={<FormattedMessage id="status.delete" />} onCancel={onClose} cancel={<FormattedMessage id="status.keep" />}>
      <SelectField label={formatMessage({ id: 'status.move_to' })} help={formatMessage({ id: 'status.move_to.help' })} {...fieldOf(form, 'move_to')}>
        <option value="">{formatMessage({ id: 'status.move_to.none' })}</option>
        {project.statuses
          .filter(s => s.id !== status.id)
          .map(s => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))}
      </SelectField>
    </Form>
  )
}
