import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { WorkspaceSummary } from '../../api/gen/types'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { SelectField } from '../../ui/fields'
import { say } from '../../ui/messages'

/** For a workspace whose only owner is gone. Only somebody who is in it already can become the owner. */
export function NameOwner({ workspace: { id, name, candidates }, open, onClose }: { workspace: WorkspaceSummary; open: boolean; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const form = useFields({ user_id: '' })
  const save = useChange({
    mutationFn: ({ user_id }: { user_id: string }) => ask('PUT /admin/workspaces/{id}/owners/{user_id}', { path: { id, user_id } }),
    onSuccess: async (_, { user_id }) => {
      onClose()
      await client.invalidateQueries({ queryKey: ['admin', 'workspaces'] })
      say(<FormattedMessage id="admin.workspace.name_owner.done" values={{ person: candidates.find(c => c.id === user_id)?.name, name }} />)
    },
  })
  return (
    <Dialog title={<FormattedMessage id="admin.workspace.name_owner.title" values={{ name }} />} open={open} onClose={onClose} returnTo={() => document.querySelector('main')}>
      <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id="admin.workspace.name_owner" />}>
        <p className="mt-3">
          <FormattedMessage id="admin.workspace.name_owner.text" />
        </p>
        <SelectField label={formatMessage({ id: 'admin.workspace.new_owner' })} {...fieldOf(form, 'user_id', formatMessage({ id: 'admin.workspace.new_owner.missing' }))}>
          <option value="">{formatMessage({ id: 'admin.workspace.new_owner.choose' })}</option>
          {candidates.map(c => (
            <option key={c.id} value={c.id}>
              {formatMessage({ id: 'admin.workspace.candidate' }, { name: c.name, email: c.email })}
            </option>
          ))}
        </SelectField>
      </Form>
    </Dialog>
  )
}
