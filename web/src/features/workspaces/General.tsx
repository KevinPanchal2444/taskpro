import '../../i18n/settings'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import type { WorkspaceBody } from '../../api/gen/types'
import { Button } from '../../ui/Button'
import { TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import { formClass, MarginPart } from '../../ui/small'
import { WorkspaceFields } from './fields'
import { SettingsHead } from './SettingsHead'

export function General({ workspace }: { workspace: WorkspaceBody }) {
  return (
    <>
      <SettingsHead workspace={workspace} />
      <MarginPart margin={<FormattedMessage id="workspace.general" />} as="div">
        <Settings workspace={workspace} />
      </MarginPart>
      {workspace.permissions.includes('workspace.delete') && (
        <MarginPart margin={<FormattedMessage id="workspace.delete.part" />} as="div">
          <DeletePart workspace={workspace} />
        </MarginPart>
      )}
    </>
  )
}

function Settings({ workspace }: { workspace: WorkspaceBody }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { id, name, slug, members_create_projects, members_create_tokens } = workspace
  const { form, typed } = useSettings({ name, slug, members_create_projects, members_create_tokens })
  const save = useChange({
    mutationFn: (body: Partial<Pick<WorkspaceBody, 'name' | 'slug' | 'members_create_projects' | 'members_create_tokens'>>) =>
      ask('PATCH /workspaces/{workspace_id}', { path: { workspace_id: id }, body }),
    onSuccess: async now => {
      client.setQueryData(queries.workspace(id).queryKey, now)
      await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      say(<FormattedMessage id="workspace.saved" />)
      if (now.slug !== slug) await navigate({ to: '/w/$slug/settings/general', params: { slug: now.slug }, replace: true })
    },
  })
  return (
    <div className={formClass}>
      <Form form={form} onSend={values => save.mutateAsync(typed(values))} action={<FormattedMessage id="workspace.save" />}>
        <WorkspaceFields form={form} name="name" slug="slug" />
        <TickBox label={<FormattedMessage id="workspace.members_create_projects" />} {...fieldOf(form, 'members_create_projects')} />
        <TickBox
          label={<FormattedMessage id="workspace.members_create_tokens" />}
          help={<FormattedMessage id="workspace.members_create_tokens.help" />}
          {...fieldOf(form, 'members_create_tokens')}
        />
      </Form>
    </div>
  )
}

function DeletePart({ workspace }: { workspace: WorkspaceBody }) {
  const [open, setOpen] = useState(false)
  const dialog = useDialog(() => import('./Delete').then(m => m.Delete))
  const begin = () => {
    setOpen(true)
    void dialog.load()
  }
  return (
    <div className={formClass}>
      <p className="pt-3 pb-3">
        <FormattedMessage id="workspace.delete.help" />
      </p>
      <Button working={dialog.isLoading} onClick={begin}>
        <FormattedMessage id="workspace.delete" />
      </Button>
      {dialog.show({ workspace, open, onClose: () => setOpen(false) })}
    </div>
  )
}
