import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { lazy, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import type { WorkspaceBody } from '../../api/gen/types'
import { Button } from '../../ui/Button'
import { TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import { formClass, MarginPart } from '../../ui/small'
import { Head } from '../account'
import { WorkspaceFields } from './fields'

// Not with the page, because the dialog would take the script of the page over the limit.
const Delete = lazy(() => import('./Delete').then(m => ({ default: m.Delete })))

export function General({ workspace }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'workspace.settings' })} />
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
  const form = useFields({ name, slug, members_create_projects, members_create_tokens })
  const save = useChange({
    mutationFn: (body: Pick<WorkspaceBody, 'name' | 'slug' | 'members_create_projects' | 'members_create_tokens'>) =>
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
      <Form form={form} onSend={save.mutateAsync} action={<FormattedMessage id="workspace.save" />}>
        <WorkspaceFields form={form} name="name" slug="slug" />
        <TickBox label={<FormattedMessage id="workspace.members_create_projects" />} {...fieldOf(form, 'members_create_projects')} />
        <TickBox label={<FormattedMessage id="workspace.members_create_tokens" />} {...fieldOf(form, 'members_create_tokens')} />
      </Form>
    </div>
  )
}

function DeletePart({ workspace }: { workspace: WorkspaceBody }) {
  const [open, setOpen] = useState<boolean>() // undefined: nobody has opened it yet
  return (
    <div className={formClass}>
      <p className="pt-3 pb-3">
        <FormattedMessage id="workspace.delete.help" />
      </p>
      <Button onClick={() => setOpen(true)}>
        <FormattedMessage id="workspace.delete" />
      </Button>
      {open !== undefined && (
        <Area failed={<FormattedMessage id="fault.dialog" />} loading={null}>
          <Delete workspace={workspace} open={open} onClose={() => setOpen(false)} />
        </Area>
      )}
    </div>
  )
}
