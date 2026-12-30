import '../../i18n/lists'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { ProjectBody, ViewItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useKeys } from '../../api/useKeys'
import { Dialog } from '../../ui/Dialog'
import { TextField, TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import type { Shown } from '../tasks'
import { viewOf } from './kept'

type Props = {
  workspace: WorkspaceBody
  project?: ProjectBody
  /** One that is there already, and gets another name or other readers. */
  view?: ViewItem
  /** For a new one: what the page shows. */
  shown?: Shown
  open: boolean
  onClose: () => void
}

export function SaveView({ open, onClose, view, ...rest }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-view-actions="${view?.id}"]`)
  return (
    <Dialog title={<FormattedMessage id={view ? 'view.change' : 'view.new'} />} open={open} onClose={onClose} returnTo={back}>
      <Fields view={view} onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ workspace, project, view, shown = {}, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const navigate = useNavigate()
  const { form, typed } = useSettings({ name: view?.name ?? '', shared: view?.shared ?? false })
  const withKey = useKeys()
  const inProject = view ? !!view.project_id : !!project
  // Across projects one shares with all members, and guests do not know them.
  const mayShare = inProject || workspace.permissions.includes('members.read')

  const send = async (values: { name: string; shared: boolean }) => {
    const path = { workspace_id: workspace.id }
    const refresh = () => client.invalidateQueries({ queryKey: queries.views(workspace.id).queryKey })
    const name = values.name.trim()
    if (view) {
      await ask('PATCH /workspaces/{workspace_id}/views/{id}', { path: { ...path, id: view.id }, body: typed(values) })
      await refresh()
      onClose()
    } else {
      const body = { ...values, ...viewOf(project?.id, shown), ...(project && { project_id: project.id }) }
      const { id } = await withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/views', { path, body, idempotencyKey }))
      await refresh()
      onClose()
      await navigate({ to: '/w/$slug/views/$id', params: { slug: workspace.slug, id }, search: { task: shown.task } })
    }
    say(<FormattedMessage id="view.saved" values={{ name }} />)
  }
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="view.save" />}>
      <TextField label={formatMessage({ id: 'view.name' })} autoComplete="off" {...fieldOf(form, 'name', formatMessage({ id: 'view.name.missing' }))} />
      {mayShare && (
        <TickBox
          label={formatMessage({ id: 'view.shared' })}
          help={formatMessage({ id: inProject ? 'view.shared.project' : 'view.shared.workspace' }, { workspace: workspace.name })}
          {...form.register('shared')}
        />
      )}
    </Form>
  )
}
