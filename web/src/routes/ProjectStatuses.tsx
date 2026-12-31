import '../i18n/settings'
import { Statuses } from '../features/projects/Statuses'
import { Missing } from '../ui/Missing'
import { useProject } from './useProject'

export function ProjectStatuses() {
  const { workspace, project } = useProject()
  return project.permissions.includes('project.manage') ? <Statuses key={project.id} workspace={workspace} project={project} /> : <Missing />
}
