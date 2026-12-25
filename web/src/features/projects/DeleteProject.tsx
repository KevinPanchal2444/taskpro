import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'

type Props = { workspace: WorkspaceBody; project: ProjectBody; open: boolean; onClose: () => void }

export function DeleteProject({ workspace, project: { id, name }, open, onClose }: Props) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const path = { workspace_id: workspace.id, id }
  const fetchAgain = () => client.invalidateQueries({ queryKey: queries.projects(workspace.id).queryKey })
  const restore = useMutation({
    mutationFn: () => ask('POST /workspaces/{workspace_id}/projects/{id}/restore', { path }),
    onSuccess: async () => {
      await fetchAgain()
      say(<FormattedMessage id="project.restored" values={{ name }} />)
    },
  })
  const remove = useMutation({
    mutationFn: () => ask('DELETE /workspaces/{workspace_id}/projects/{id}', { path }),
    onSuccess: async () => {
      onClose()
      await navigate({ to: '/w/$slug/projects', params: { slug: workspace.slug } })
      client.removeQueries({ queryKey: queries.project(workspace.id, id).queryKey })
      await fetchAgain()
      say(<FormattedMessage id="project.deleted" values={{ name }} />, { name: <FormattedMessage id="action.undo" />, run: () => restore.mutate() })
    },
    onError: onClose,
  })
  return (
    <Dialog title={<FormattedMessage id="project.delete.title" values={{ name }} />} open={open} onClose={onClose}>
      <p className="mt-3">
        <FormattedMessage id="project.delete.text" />
      </p>
      <div className={endsClass}>
        <Button onClick={onClose}>
          <FormattedMessage id="project.keep" />
        </Button>
        <Button kind="delete" working={remove.isPending} onClick={() => remove.mutate()}>
          <FormattedMessage id="project.delete" />
        </Button>
      </div>
    </Dialog>
  )
}
