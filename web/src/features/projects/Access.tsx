import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { SelectField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { rightsOverAccess } from './rightsOverPerson'
import { VisibilityChoices } from './VisibilityChoices'

type Props = { workspace: WorkspaceBody; project: ProjectBody; open: boolean; onClose: () => void }

export function Access({ open, onClose, ...rest }: Props) {
  return (
    <Dialog title={<FormattedMessage id="project.access.change" />} open={open} onClose={onClose}>
      <Fields onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ workspace, project, onClose }: Omit<Props, 'open'>) {
  const { id, visibility, default_role } = project
  const may = rightsOverAccess(project)
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { form, typed } = useSettings({ visibility, default_role })
  const save = useChange({
    mutationFn: (body: Partial<Pick<ProjectBody, 'visibility' | 'default_role'>>) =>
      ask('PATCH /workspaces/{workspace_id}/projects/{id}', { path: { workspace_id: workspace.id, id }, body }),
    onSuccess: async now => {
      client.setQueryData(queries.project(workspace.id, id).queryKey, now)
      await client.invalidateQueries({ queryKey: queries.workspace(workspace.id).queryKey })
      onClose()
      say(<FormattedMessage id="project.access.saved" />)
    },
  })
  return (
    <Form form={form} onSend={values => save.mutateAsync(typed(values))} onCancel={onClose} action={<FormattedMessage id="project.access.save" />}>
      {may.visibility && <VisibilityChoices workspace={workspace} {...fieldOf(form, 'visibility')} />}
      {form.watch('visibility') === 'workspace' && (
        <SelectField label={formatMessage({ id: 'project.default_role' })} {...fieldOf(form, 'default_role')}>
          {may.roles.map(role => (
            <option key={role} value={role}>
              {formatMessage({ id: `project.default_role.${role}` })}
            </option>
          ))}
        </SelectField>
      )}
    </Form>
  )
}
