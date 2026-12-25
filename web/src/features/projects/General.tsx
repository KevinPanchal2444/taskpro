import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { TextArea, TextField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { formClass, MarginPart } from '../../ui/small'
import { mayArchive } from './rights'
import { SettingsHead } from './SettingsHead'

type Props = { workspace: WorkspaceBody; project: ProjectBody }

export function ProjectGeneral({ workspace, project }: Props) {
  return (
    <>
      <SettingsHead workspace={workspace} project={project} page="general" />
      {project.permissions.includes('project.manage') && (
        <MarginPart margin={<FormattedMessage id="project.settings.general" />} as="div">
          <Settings workspace={workspace} project={project} />
        </MarginPart>
      )}
      {mayArchive(project) && (
        <MarginPart margin={<FormattedMessage id="project.archive.part" />} as="div">
          <ArchivePart workspace={workspace} project={project} />
        </MarginPart>
      )}
      {project.permissions.includes('project.delete') && (
        <MarginPart margin={<FormattedMessage id="project.delete.part" />} as="div">
          <DeletePart workspace={workspace} project={project} />
        </MarginPart>
      )}
    </>
  )
}

/** The answer of the server is the project as it is now, and the lists of projects follow. */
function useTake(workspace: string, project: string) {
  const client = useQueryClient()
  return async (now: ProjectBody) => {
    client.setQueryData(queries.project(workspace, project).queryKey, now)
    await client.invalidateQueries({ queryKey: queries.projects(workspace).queryKey })
  }
}

function Settings({ workspace, project: { id, key, name, description } }: Props) {
  const { formatMessage } = useIntl()
  const take = useTake(workspace.id, id)
  const { form, typed } = useSettings({ name, description })
  const save = useChange({
    mutationFn: (body: Partial<Pick<ProjectBody, 'name' | 'description'>>) =>
      ask('PATCH /workspaces/{workspace_id}/projects/{id}', { path: { workspace_id: workspace.id, id }, body }),
    onSuccess: async now => {
      await take(now)
      say(<FormattedMessage id="project.saved" />)
    },
  })
  return (
    <div className={formClass}>
      <Form form={form} onSend={values => save.mutateAsync(typed(values))} action={<FormattedMessage id="project.save" />}>
        <TextField label={formatMessage({ id: 'project.name' })} autoComplete="off" {...fieldOf(form, 'name', formatMessage({ id: 'project.name.missing' }))} />
        <TextArea label={formatMessage({ id: 'project.description' })} {...fieldOf(form, 'description')} />
        <p className="mt-2 text-muted">
          <FormattedMessage id="project.key.fixed" values={{ key: <strong className="text-ink">{key}</strong>, first: `${key}-1` }} />
        </p>
      </Form>
    </div>
  )
}

/** One button for both ways, so that the focus stays where it is. */
function ArchivePart({ workspace, project: { id, name, archived_at } }: Props) {
  const take = useTake(workspace.id, id)
  const isArchived = !!archived_at
  const change = useMutation({
    mutationFn: (archived: boolean) => ask('PATCH /workspaces/{workspace_id}/projects/{id}', { path: { workspace_id: workspace.id, id }, body: { archived } }),
    onSuccess: async (now, archived) => {
      await take(now)
      say(<FormattedMessage id={archived ? 'project.archived' : 'project.unarchived'} values={{ name }} />)
    },
  })
  return (
    <div className={formClass}>
      <p className="pt-3 pb-3">
        <FormattedMessage id={isArchived ? 'project.unarchive.help' : 'project.archive.help'} />
      </p>
      <Button working={change.isPending} onClick={() => change.mutate(!isArchived)}>
        <FormattedMessage id={isArchived ? 'project.unarchive' : 'project.archive'} />
      </Button>
    </div>
  )
}

function DeletePart({ workspace, project }: Props) {
  const [open, setOpen] = useState(false)
  const dialog = useDialog(() => import('./DeleteProject').then(m => m.DeleteProject))
  const begin = () => {
    setOpen(true)
    void dialog.load()
  }
  return (
    <div className={formClass}>
      <p className="pt-3 pb-3">
        <FormattedMessage id="project.delete.help" />
      </p>
      <Button working={dialog.isLoading} onClick={begin}>
        <FormattedMessage id="project.delete" />
      </Button>
      {dialog.show({ workspace, project, open, onClose: () => setOpen(false) })}
    </div>
  )
}
