import '../../i18n/projects'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { suggestKey } from './suggestKey'
import { VisibilityChoices } from './VisibilityChoices'

/** Only the name has to be typed. The key follows it until somebody writes their own. */
export function NewProject({ workspace, open, onClose }: { workspace: WorkspaceBody; open: boolean; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const navigate = useNavigate()
  const { id, slug } = workspace
  const [suggested, setSuggested] = useState('')
  const form = useFields<Pick<ProjectBody, 'name' | 'key' | 'visibility'>>({ name: '', key: '', visibility: 'workspace' })
  const withKey = useKeys()
  const create = useChange({
    mutationFn: (body: Pick<ProjectBody, 'name' | 'key' | 'visibility'>) =>
      withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/projects', { path: { workspace_id: id }, body, idempotencyKey })),
    onSuccess: async project => {
      client.setQueryData(queries.project(id, project.id).queryKey, project)
      await client.invalidateQueries({ queryKey: queries.projects(id).queryKey })
      onClose()
      form.reset()
      setSuggested('')
      await navigate({ to: '/w/$slug/p/$key', params: { slug, key: project.key } })
      say(<FormattedMessage id="project.created" values={{ name: project.name }} />)
    },
  })
  const forName = fieldOf(form, 'name', formatMessage({ id: 'project.name.missing' }))
  const forKey = fieldOf(form, 'key', formatMessage({ id: 'project.key.missing' }))
  const follow = (name: string) => {
    if (form.getValues('key') !== suggested) return
    const taken = (client.getQueryData(queries.projects(id).queryKey) ?? []).map(p => p.key)
    const next = name.trim() && suggestKey(name, taken)
    setSuggested(next)
    form.setValue('key', next)
  }
  return (
    <Dialog title={<FormattedMessage id="project.new" />} open={open} onClose={onClose}>
      <Form
        form={form}
        onSend={values => create.mutateAsync({ ...values, key: values.key.trim().toUpperCase() })}
        onCancel={onClose}
        action={<FormattedMessage id="project.new" />}
      >
        <TextField
          label={formatMessage({ id: 'project.name' })}
          autoComplete="off"
          {...forName}
          onChange={e => {
            void forName.onChange(e)
            follow(e.target.value)
          }}
        />
        <TextField label={formatMessage({ id: 'project.key' })} help={formatMessage({ id: 'project.key.help' })} autoComplete="off" autoCapitalize="characters" spellCheck={false} {...forKey} />
        <VisibilityChoices workspace={workspace} {...fieldOf(form, 'visibility')} />
      </Form>
    </Dialog>
  )
}
