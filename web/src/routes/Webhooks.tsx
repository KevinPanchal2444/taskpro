import { SettingsHead as ProjectHead } from '../features/projects/SettingsHead'
import { Webhooks } from '../features/webhooks'
import { SettingsHead } from '../features/workspaces'
import { Missing } from '../ui/Missing'
import { useProject } from './useProject'
import { useWorkspace } from './useWorkspace'

export function WorkspaceWebhooks() {
  const workspace = useWorkspace()
  if (!workspace.permissions.includes('webhooks.manage')) return <Missing />
  return (
    <>
      <SettingsHead workspace={workspace} />
      <Webhooks key={workspace.id} workspace={workspace.id} />
    </>
  )
}

export function ProjectWebhooks() {
  const { workspace, project } = useProject()
  if (!project.permissions.includes('project.manage')) return <Missing />
  return (
    <>
      <ProjectHead workspace={workspace} project={project} page="webhooks" />
      <Webhooks key={project.id} workspace={workspace.id} project={project.id} />
    </>
  )
}
